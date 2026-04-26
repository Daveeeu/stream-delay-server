# Deploy

## Szerver cél

- Host: `217.144.53.91`
- SSH user: `jandl`
- App path: `/srv/apps/dev-webcam`
- Data path: `/srv/data/cs2-webcam-delay`
- Domain: `dev-webcam.jandldavid.hu`

## DNS

Cloudflare vagy más DNS szolgáltató alatt legyen `A` rekord:

- `dev-webcam.jandldavid.hu -> 217.144.53.91`

## Szerveroldali fájlok

Az app könyvtárban szükséges:

- `.env.production`
- `docker-compose.prod.yml`
- `Dockerfile`
- `nginx/default.conf`
- `srs/srs.conf`

Traefik dynamic route:

- `/srv/apps/traefik/dynamic/dev-webcam.jandldavid.hu.yml`

## Első bootstrap deploy

```bash
ssh -i ~/.ssh/marrygallery_actions jandl@217.144.53.91
mkdir -p /srv/apps/dev-webcam
mkdir -p /srv/data/cs2-webcam-delay/hls/live
```

Repo feltöltése után:

```bash
cd /srv/apps/dev-webcam
cp .env.production.example .env.production
nano .env.production
docker compose --env-file .env.production -f docker-compose.prod.yml up -d --build
```

## Ellenőrzés

```bash
cd /srv/apps/dev-webcam
docker compose --env-file .env.production -f docker-compose.prod.yml ps
docker compose --env-file .env.production -f docker-compose.prod.yml logs -f
curl -I http://127.0.0.1:18081/admin/login
curl -kI https://dev-webcam.jandldavid.hu/admin/login
```

## RTMP ingest

OBS:

- Server: `rtmp://dev-webcam.jandldavid.hu/live`
- Stream key: dashboardon generált kulcs

## HLS endpointok

- Realtime: `https://dev-webcam.jandldavid.hu/live/{stream_key}.m3u8`
- Delayed: `https://dev-webcam.jandldavid.hu/delay/{stream_key}.m3u8`
