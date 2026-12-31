# Background

A bridge that keeps a local video feed of your Nanit cameras, for Home Assistant and anything else that reads RTMP,
and can publish the room temperature and humidity over MQTT.

This fork is maintained by [Geesu](https://github.com/Geesu). It continues
[indiefan/home_assistant_nanit](https://github.com/indiefan/home_assistant_nanit), which added Nanit's (now required)
2FA login to the original project, [adam.stanek/nanit](https://gitlab.com/adam.stanek/nanit). Neither is maintained
any more. It talks to Nanit the way their app does; there is no official API, so Nanit can break it at any time.

Changed here so far: the connection to the cameras and the session are far more robust, the video port can be
limited to known addresses, a camera can stream only while someone watches, the login is a command of the program
that says what went wrong, and the image is small, runs on Debian 13 and has a health check. The
[releases](https://github.com/Geesu/home_assistant_nanit/releases) list every change.

# Installation (Docker)

## Pull the Docker Image

While it is possible to build the image locally from the included Dockerfile, it is recommended to install and update by pulling the image from the GitHub Container Registry. To pull the image manually without running the container, run:

`docker pull ghcr.io/geesu/home_assistant_nanit`

## Authentication

Nanit accounts log in with a second factor, a code sent by email. So before the bridge can run, you log in once by hand. That creates a session file, which the bridge keeps up to date from then on. The `/data` volume of the login must be the same one the bridge runs with later.

### Log in

Replace `/path/to/data` with the directory where the session is to be kept:

`docker run --rm -it -v /path/to/data:/data ghcr.io/geesu/home_assistant_nanit login`

It asks for your Nanit email and password, then for the code that Nanit emails you. If Nanit does not accept the login, it says why and saves nothing. Run it again whenever the bridge reports that its session has expired.

** Important Note regarding Security**
The refresh token provides complete access to your Nanit account without requiring any additional account information, so be sure to protect your system from access by unauthorized parties, and proceed at your own risk.

The login creates `session.json` readable by its owner only. A session file that exists keeps its mode and its owner. If your file comes from an earlier version, it may be readable by every user of the system: run `chmod 600 /path/to/data/session.json` once.

## Docker Run

Now that the initial authentication has been done, and the refresh token has been generated, it's time to start the container:

```bash
# Note: use your local IP, reachable from Cam (not 127.0.0.1 nor localhost)

docker run \
  -d \
  --name=nanit \
  --restart unless-stopped \
  -v /path/to/data:/data \
  -e NANIT_RTMP_ADDR=xxx.xxx.xxx.xxx:1935 \
  -p 1935:1935 \
  ghcr.io/geesu/home_assistant_nanit
```

If this is your initial run, you may want to omit the `-d` flag so you can observe the output to find your `baby_uid` (which will be needed later if you plan on connecting anything to the feed, like Home Assistant). After getting the baby id (which won't change) you can stop the container and restart it with the `-d` flag.

As a note, the NANIT_RTMP_ADDR should be the local ip address of your docker environment, NOT the ip address of your nanit camera. 

## Configuration

The bridge is configured with environment variables: `-e NAME=value` on `docker run`, an `environment:` list in a compose file, or a `.env` file. Only `NANIT_RTMP_ADDR` is required. [.env.sample](.env.sample) describes every setting in more detail.

### Video

| Setting | Default | What it does |
|---|---|---|
| `NANIT_RTMP_ADDR` | required | Address and port of the bridge as the cameras reach it, for example `192.168.1.10:1935`. The bridge listens on that port. |
| `NANIT_RTMP_ALLOWED_IPS` | empty (anyone) | Addresses and networks that may connect to the video port, separated by commas: your cameras and whatever plays the streams. |
| `NANIT_RTMP_ON_DEMAND` | `false` | `true` asks a camera for its stream only while a viewer is connected. `false` keeps every stream running all the time. |
| `NANIT_RTMP_ON_DEMAND_IDLE` | `120` | Seconds a stream on demand keeps running after its last viewer has left. |
| `NANIT_RTMP_READ_TIMEOUT` | `30` | Seconds without a packet after which a stream counts as ended and is asked for again. `0` turns this off. |
| `NANIT_RTMP_ENABLED` | `true` | `false` turns the video part off, for sensors over MQTT only. |

**Limit who can connect.** The video port has no login. Without `NANIT_RTMP_ALLOWED_IPS`, anyone on your network who reaches the port can watch a stream or publish one in place of a camera. Example: `-e NANIT_RTMP_ALLOWED_IPS=192.168.1.50,192.168.1.51,192.168.1.10` for two cameras and Home Assistant. Programs on the Docker host itself arrive from the gateway of the Docker network, usually `172.17.0.1`.

**Streams on demand.** By default every camera streams to the bridge around the clock, which suits a recorder. If the only viewer is a dashboard that you open now and then, set `NANIT_RTMP_ON_DEMAND=true`: the camera is asked for its stream when the first viewer connects and told to stop after the last one has left. The first picture then takes a few seconds longer, and the camera holds no connection for the bridge while nobody watches.

### Login

| Setting | Default | What it does |
|---|---|---|
| `NANIT_SESSION_FILE` | `/data/session.json` | Where the session that the login creates is kept. Mount `/data` so it survives a new container. |
| `NANIT_REFRESH_TOKEN` | empty | A refresh token to start from, in place of a session file. |
| `NANIT_EMAIL`, `NANIT_PASSWORD` | empty | Login with the account itself, without a session file. An account with two-factor login needs the session file instead. |

### MQTT (optional)

| Setting | Default | What it does |
|---|---|---|
| `NANIT_MQTT_ENABLED` | `false` | `true` publishes the sensors (temperature, humidity, night light, standby) to an MQTT broker. |
| `NANIT_MQTT_BROKER_URL` | required with MQTT | For example `tcp://192.168.1.10:1883`. |
| `NANIT_MQTT_USERNAME`, `NANIT_MQTT_PASSWORD` | empty | Login at the broker. |
| `NANIT_MQTT_CLIENT_ID` | `nanit` | Client name at the broker. |
| `NANIT_MQTT_PREFIX` | `nanit` | First part of every topic. |
| `NANIT_EVENTS_POLLING` | `false` | `true` asks Nanit for sound and motion events and publishes them. |
| `NANIT_EVENTS_POLLING_INTERVAL` | `30` | Seconds between two such requests. |
| `NANIT_EVENTS_MESSAGE_TIMEOUT` | `300` | Events older than this many seconds are left out. |

### Other

| Setting | Default | What it does |
|---|---|---|
| `NANIT_LOG_LEVEL` | `info` | `trace`, `debug`, `info`, `warn` or `error`. |
| `NANIT_DATA_DIR` | `/data` | Directory for the files the bridge keeps. |
| `NANIT_WS_PING_INTERVAL` | `20` | Seconds between two pings on the connection to the camera. |
| `NANIT_WS_IDLE_TIMEOUT` | `70` | Seconds without data after which that connection is made again. `0` turns this off. |
| `NANIT_SHUTDOWN_TIMEOUT` | `8` | Seconds the bridge takes at most to stop the streams when it is told to stop. |
| `NANIT_HEALTH_FILE` | `/tmp/nanit-health.json` | Where the bridge writes how it is doing, for the health check. Empty turns it off. |

### Health check

The image has a Docker health check, so `docker ps` shows `healthy` or `unhealthy`. The bridge counts as healthy when it runs and has been connected to at least one camera through the Nanit service within the last 10 minutes. A single camera that is switched off, or a stream that nobody watches, does not make it unhealthy. Docker only shows the result; it restarts nothing by itself. For the reason in a line: `docker exec nanit /app/bin/nanit healthcheck`.

## Home Assistant

Once the server is running and mirroring the feed, you can then setup an entity in Home Assistant. Open your `configuration.yaml` file and add the following:

```
camera:
- name: Nanit
  platform: ffmpeg
  input: rtmp://xxx.xxx.xxx.xxx:1935/local/[your_baby_uid]
```

Restart Home Assistant and you should now have a camera entity named Nanit for use in dashboards.
