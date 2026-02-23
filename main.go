package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/shogo82148/androidbinary/apk"
)

// GroupConfig defines a set of devices to update together.
type GroupConfig struct {
	Name            string   `json:"name"`
	ApkFile         string   `json:"apkFile"`         // APK filename inside apkDir (e.g. "com.azq_3.25.58.apk")
	Port            int      `json:"port"`            // TCP port to serve the APK on (optional, auto-selected if 0)
	TargetDate      string   `json:"targetDate"`      // When to start sending update commands (Asia/Bangkok)
	IntervalMinutes int      `json:"intervalMinutes"` // How often to resend commands (default: 10)
	Imeis           []string `json:"imeis"`
}

// Config is the top-level configuration file structure.
type Config struct {
	ApkDir  string        `json:"apkDir"`  // Directory containing <version>.apk files
	Servers []string      `json:"servers"` // MQTT broker servers
	Groups  []GroupConfig `json:"groups"`
}

type CommandOptions struct {
	Timeout int32 `json:"timeout"`
}

type Command struct {
	Type    string         `json:"type"`
	Message string         `json:"message"`
	Options CommandOptions `json:"options"`
}

var baseCommands = []string{
	"VERSION=$(dumpsys package com.azq | grep versionCode | sed -E 's/.*versionCode=([0-9]+).*/\\1/')",
	"echo current_version = $VERSION",
	"[ $VERSION -lt $TARGET_VER ]",
	"echo start download apk",
	"nc apk.azenqos.com $TARGET_PORT < /dev/null > /data/local/tmp/azq.apk",
	"echo chmod 777",
	"chmod 777 /data/local/tmp/azq.apk",
	"echo start install",
	"pm install -r -g /data/local/tmp/azq.apk",
	"am start -n com.azq/.MainMenuActivity",
	"sleep 10",
	"echo installed",
}

// loadConfig reads and parses the JSON config file.
func loadConfig(filename string) (*Config, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func sendCmd(server string, imeis []string, command []byte) error {
	fmt.Printf("  server: %s\n", server)

	opts := mqtt.NewClientOptions().
		AddBroker(fmt.Sprintf("wss://%s/mqtt", server)).
		SetUsername("azq").
		SetPassword("1~J}7/HLmrI&[~/9t7bQmApl3H?\"9AuNT#x=}SF?7@i£rW\\;CI")
	opts.SetTLSConfig(&tls.Config{InsecureSkipVerify: true})
	client := mqtt.NewClient(opts)

	if token := client.Connect(); token.Wait() && token.Error() != nil {
		return token.Error()
	}
	defer client.Disconnect(250)

	for _, imei := range imeis {
		fmt.Printf("  sent command to %s\n", imei)
		topic := fmt.Sprintf("%s/notify", imei)
		// Clear any previously retained message on this topic.
		// client.Publish(topic, 0, true, []byte{}).Wait()
		token := client.Publish(topic, 0, true, command)
		token.Wait()
	}

	return nil
}

func sendCmdAll(servers []string, imeis []string, command []byte) {
	for _, server := range servers {
		if err := sendCmd(server, imeis, command); err != nil {
			fmt.Printf("Error sending to server %s: %v\n", server, err)
		}
	}
}

func sleep(mills int64) {
	if mills > 0 {
		time.Sleep(time.Duration(mills) * time.Millisecond)
	}
}

// runGroup handles the full lifecycle for one device group:
//  1. Reads the APK file and extracts the version number from its manifest
//  2. Starts serving the APK file on an available port
//  3. Waits until targetDate
//  4. Sends update commands every 10 minutes
func runGroup(group GroupConfig, servers []string, apkDir string, location *time.Location) {
	log.Printf("[%s] Starting — apkFile=%s, devices=%d, targetDate=%s",
		group.Name, group.ApkFile, len(group.Imeis), group.TargetDate)

	apkPath := filepath.Join(apkDir, group.ApkFile)
	if !IsFileExists(apkPath) {
		log.Printf("[%s] APK file not found: %s", group.Name, apkPath)
		return
	}

	// Extract version number from the APK manifest automatically.
	versionNumber, err := extractVersionFromAPK(apkPath)
	if err != nil {
		log.Printf("[%s] Failed to extract version from APK: %v", group.Name, err)
		return
	}
	log.Printf("[%s] Detected version: %s", group.Name, versionNumber)

	// Determine the preferred port: explicit config > version number > 0 (auto).
	preferred := group.Port
	if preferred == 0 {
		if p, err := strconv.Atoi(versionNumber); err == nil && p >= 1 && p <= 65535 {
			preferred = p
		}
	}

	// Bind the listener now so we know the actual port before sending the command.
	ln, portNumber, err := findAvailablePort(preferred)
	if err != nil {
		log.Printf("[%s] Failed to find an available port: %v", group.Name, err)
		return
	}
	log.Printf("[%s] Serving APK on port %d", group.Name, portNumber)

	// Start serving the APK immediately so devices can download as soon as the
	// command reaches them.
	go serveFile(ln, apkPath)

	// Build the shell command string.
	fullCommands := append([]string{
		"TARGET_VER=" + versionNumber,
		"TARGET_PORT=" + strconv.Itoa(portNumber),
	}, baseCommands...)
	command := Command{
		Type:    "CMD",
		Message: strings.Join(fullCommands, " && "),
		Options: CommandOptions{Timeout: 3600},
	}
	marshalledCommand, _ := json.Marshal(command)

	// Wait until the scheduled target date.
	targetDate, err := time.ParseInLocation("2006-01-02T15:04:05", group.TargetDate, location)
	if err != nil {
		log.Printf("[%s] Error parsing targetDate '%s': %v", group.Name, group.TargetDate, err)
		return
	}
	mills := targetDate.Sub(time.Now().In(location)).Milliseconds()
	log.Printf("[%s] Sleeping until %s (%d ms)", group.Name, targetDate, mills)
	sleep(mills)

	interval := group.IntervalMinutes
	if interval <= 0 {
		interval = 10
	}

	// Send commands in a loop at the configured interval.
	for {
		log.Printf("[%s] Sending update commands to %d device(s)", group.Name, len(group.Imeis))
		sendCmdAll(servers, group.Imeis, marshalledCommand)
		log.Printf("[%s] Sleeping for %d minutes", group.Name, interval)
		sleep(int64(interval) * 60 * 1000)
	}
}

func main() {
	if len(os.Args) < 2 {
		log.Fatalf("Usage: %s <config.json>", os.Args[0])
	}

	cfg, err := loadConfig(os.Args[1])
	if err != nil {
		log.Fatalf("Error loading config: %v", err)
	}
	if cfg.ApkDir == "" {
		log.Fatalf("'apkDir' must be set in config")
	}
	if len(cfg.Servers) == 0 {
		log.Fatalf("'servers' must not be empty in config")
	}
	if len(cfg.Groups) == 0 {
		log.Fatalf("No groups defined in config")
	}

	location, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		log.Fatalf("Error loading timezone: %v", err)
	}

	log.Printf("Loaded %d group(s)", len(cfg.Groups))
	for _, g := range cfg.Groups {
		log.Printf("  [%s] apkFile=%s devices=%d targetDate=%s",
			g.Name, g.ApkFile, len(g.Imeis), g.TargetDate)
	}

	// Run all groups concurrently.
	for _, g := range cfg.Groups {
		group := g // capture loop variable
		go runGroup(group, cfg.Servers, cfg.ApkDir, location)
	}

	// Block forever.
	select {}
}

// extractVersionFromAPK reads the versionCode from an APK's manifest.
func extractVersionFromAPK(apkPath string) (string, error) {
	pkg, err := apk.OpenFile(apkPath)
	if err != nil {
		return "", fmt.Errorf("open APK: %w", err)
	}
	defer pkg.Close()

	versionCode, err := pkg.Manifest().VersionCode.Int32()
	if err != nil {
		return "", fmt.Errorf("read versionCode: %w", err)
	}
	return strconv.Itoa(int(versionCode)), nil
}

// findAvailablePort tries to bind to the preferred port.
// If preferred is 0 or the port is already in use, the OS assigns a free port.
// Returns the listener and the actual bound port.
func findAvailablePort(preferred int) (net.Listener, int, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", preferred))
	if err != nil {
		log.Printf("Port %d unavailable (%v), finding a free port automatically...", preferred, err)
		ln, err = net.Listen("tcp", ":0")
		if err != nil {
			return nil, 0, err
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	return ln, port, nil
}

func serveFile(ln net.Listener, filePath string) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			fmt.Println(err)
			continue
		}
		go handleConnection(conn, filePath)
	}
}

func handleConnection(conn net.Conn, filePath string) {
	defer conn.Close()
	file, err := os.Open(filePath)
	if err != nil {
		log.Printf("Error opening file: %s", err)
		return
	}
	defer file.Close()
	_, err = io.Copy(conn, file)
	if err != nil {
		log.Printf("Error writing to socket: %s", err)
		return
	}
	log.Println("File sent successfully")
}

func IsFileExists(filename string) bool {
	info, err := os.Stat(filename)
	if os.IsNotExist(err) {
		return false
	}
	return !info.IsDir()
}
