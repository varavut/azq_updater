# Run with docker

sudo docker run --rm -d --network host -v ${PWD}/azq_5g_2533.apk:/azq.apk -v ${PWD}/32533_config.json:/config.json --name ais_azq_32533_update ykasidit/azq_updater:1.2 /azq.apk 32533 /config.json

sudo docker run --rm -d --network host -v ${PWD}/azq_5g_2556.apk:/azq.apk -v ${PWD}/32556_config.json:/config.json --name ais_azq_32556_update ykasidit/azq_updater:1.2 /azq.apk 32556 /config.json

sudo docker run --rm -d --network host -v ${PWD}/azq_5g_2558.apk:/azq.apk -v ${PWD}/32558_config.json:/config.json --name ais_azq_32558_update ykasidit/azq_updater:1.2 /azq.apk 32558 /config.json

sudo docker run --rm --network host -v ${PWD}/azq_5g_2558.apk:/azq.apk -v ${PWD}/example_config.json:/config.json --name example_update ykasidit/azq_updater:1.2 /azq.apk 32558 /config.json

sudo docker run --rm --network host -v ${PWD}:/azq -v ${PWD}/example_config.json:/config.json --name example_update ykasidit/azq_updater:1.3 /config.json

sudo docker run --rm -d --network host -v ${PWD}:/azq -v ${PWD}/smartbox_20260223.json:/config.json --name smartbox_20260223_update ykasidit/azq_updater:1.3 /config.json