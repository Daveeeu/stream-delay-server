# CS2 Webcam Delay Server

Docker alapú CS2 esport webcam delay rendszer Go backenddel, SRS RTMP ingesttel, SQLite admin felülettel és valós delayed HLS playlist generálással.

## Funkciók

- Több játékos OBS webcam stream fogadása egyetlen RTMP ingest ponton keresztül
- SRS alapú realtime HLS kimenet transzkódolás nélkül
- Go alapú delayed HLS endpoint, amely a meccshez tartozó GOTV delay szerint szolgál ki régebbi szegmenseket
- Session alapú admin belépés
- Meccs és játékos CRUD felület
- Automatikus stream key generálás és újragenerálás
- SRS API alapú ONLINE / OFFLINE státusz lekérdezés 5 másodpercenként
- Opcionális Nginx reverse proxy, hogy a producer egy domain alatt kapja a realtime és delayed linkeket

## Projektstruktúra

```text
cs2-webcam-delay/
├── docker-compose.yml
├── Dockerfile
├── .env.example
├── README.md
├── cmd/
│   └── server/
│       └── main.go
├── internal/
│   ├── config/
│   ├── database/
│   ├── handlers/
│   ├── models/
│   ├── services/
│   ├── srs/
│   └── delay/
├── web/
│   ├── templates/
│   └── static/
├── srs/
│   └── srs.conf
├── nginx/
│   └── default.conf
└── data/
    ├── app.db
    └── hls/
```

## Telepítés

1. Másold le a mintafájlt:

```bash
cp .env.example .env
```

2. Állítsd be legalább ezeket az értékeket a `.env` fájlban:

- `ADMIN_EMAIL`
- `ADMIN_PASSWORD`
- `SESSION_KEY`
- `PUBLIC_HTTP_BASE_URL`
- `PUBLIC_RTMP_BASE_URL`

3. Indítás:

```bash
docker compose up -d --build
```

## Első admin belépés

- Admin felület: `http://localhost/admin/login`
- E-mail: a `.env` fájlban megadott `ADMIN_EMAIL`
- Jelszó: a `.env` fájlban megadott `ADMIN_PASSWORD`

Az első induláskor a backend létrehozza az `admins` tábla első felhasználóját.

## Meccs létrehozása

1. Lépj be az admin felületre.
2. Nyisd meg az `Új meccs` oldalt.
3. Add meg a meccs nevét és a `GOTV delay` értéket másodpercben.
4. Mentés után a meccs szerkesztő oldalára kerülsz.

## Játékosok hozzáadása

1. A meccs oldalán töltsd ki az `Új játékos` űrlapot.
2. A rendszer automatikusan generál egy egyedi, 32+ karakteres stream key-t.
3. Minden játékosnál megjelenik:
   - OBS Server
   - OBS Stream Key
   - Realtime preview URL
   - Delayed broadcast URL

## OBS beállítás játékosnak

- Service: `Custom`
- Server: `rtmp://SERVER_DOMAIN/live`
- Stream key: a dashboardon generált `stream_key`

Példa:

```text
Server: rtmp://server.hu/live
Stream key: player1_cam_0123456789abcdef0123456789abcdef
```

A játékos csak egyszer streamel fel, ebből készül el ugyanaz az ingest stream realtime és delayed formában is.

## Producer OBS realtime link

```text
http://SERVER_DOMAIN/live/{stream_key}.m3u8
```

## Producer OBS delayed link

```text
http://SERVER_DOMAIN/delay/{stream_key}.m3u8
```

## GOTV delay és webcam delay szinkron

Ha a CS2 GOTV delay például `300` másodperc, akkor a meccshez is `300` másodpercet állíts be. A `/delay/{stream_key}.m3u8` endpoint a realtime HLS playlistből olyan szegmenseket ad vissza, amelyek körülbelül 300 másodperccel korábbiak. Így a producer OBS-ben a delayed linket használva a webcam feed időben közel szinkronba kerül a GOTV képpel.

Fontos: ez nem egyszerűen egy hosszú HLS ablak. A Go backend a live playlistből ténylegesen korábbi szegmenseket választ ki, ezért a delayed endpoint nem a legfrissebb szegmenseket szolgálja ki.

## SRS és delayed működés

- RTMP ingest: `1935`
- HLS kiszolgálás: `8080`
- SRS API: `1985` belső hálón
- HLS fragment: `2 mp`
- HLS window: `360 mp`
- Transzkódolás nincs, csak HLS darabolás és remux
- HLS fájlok: `/data/hls/live`
- Delayed playlist endpoint: Go backend `/delay/{stream_key}.m3u8`

## SRS API státusz

A dashboard 5 másodpercenként lekérdezi az SRS `GET /api/v1/streams` API-ját, és a `publish.active` mezőből dönti el, hogy az adott `stream_key` ONLINE vagy OFFLINE.

## Publish auth hook előkészítés

Az alkalmazás tartalmazza a `POST /hooks/srs/on_publish` végpontot, amely adatbázis alapján ellenőrzi, hogy az adott `stream_key` aktív játékoshoz tartozik-e.

Bekapcsolás:

1. `.env` fájlban:

```env
ENABLE_PUBLISH_HOOK=true
```

2. Az `srs/srs.conf` fájlban egészítsd ki a `http_hooks` blokkot, például:

```conf
http_hooks {
    enabled     on;
    on_publish  http://app:8081/hooks/srs/on_publish;
}
```

Így csak adatbázisban szereplő, aktív stream key-vel lehet publisholni.

## Curl példák

Delayed playlist lekérés:

```bash
curl -i http://localhost/delay/test_cam.m3u8
```

Match státusz API:

```bash
curl -b cookie.txt http://localhost/api/matches/1/status
```

## FFmpeg teszt

```bash
ffmpeg -re -i sample.mp4 -c copy -f flv rtmp://localhost/live/test_cam
```

Admin felületen ehhez érdemes létrehozni egy `test_cam` stream kulcsú játékost vagy ideiglenesen átírni a kulcsot.

## Hibakeresés

- App logok:

```bash
docker compose logs -f app
```

- SRS logok:

```bash
docker compose logs -f srs
```

- Realtime HLS ellenőrzés:

```bash
curl -I http://localhost/live/{stream_key}.m3u8
```

- Delayed HLS ellenőrzés:

```bash
curl http://localhost/delay/{stream_key}.m3u8
```

Ha a delayed playlist eleinte `503` választ ad, az azt jelenti, hogy még nincs elegendő mennyiségű bufferelt HLS szegmens a kívánt késleltetéshez.

## Portok

- `80`: Nginx reverse proxy, admin és unified HTTP endpointok
- `8081`: Go admin app közvetlenül
- `1935`: RTMP ingest
- `8080`: SRS HTTP/HLS
- `1985`: SRS API, compose hálón belül használva

## Szerver követelmények

Minimum:

- 2 vCPU
- 4 GB RAM
- 40 GB SSD

Ajánlott:

- 4 vCPU
- 8 GB RAM
- 80 GB NVMe
- 1 Gbit hálózat

Bitrate ajánlás:

- 720p30 webcam: 2500-3500 kbps
- 1080p30 webcam: 4000-6000 kbps

Tárhely számítás:

- 3 Mbps ≈ 112 MB / 5 perc / játékos
- 5 játékos ≈ 560 MB + overhead
- A HLS window miatt ajánlott több GB szabad tárhely

## Production javaslatok

- Használj valódi domaint és HTTPS-t reverse proxy mögött
- A `1985` SRS API portot ne nyisd ki publikus internetre
- Kapcsold be a publish auth hookot
- Tedd a `data` könyvtárat gyors SSD vagy NVMe háttértárra
- Tedd a Nginx elé Cloudflare vagy dedikált tűzfal szabályozást
- Állíts be naplóforgatást és monitorozást

## Reverse proxy / domain / HTTPS javaslat

- A `PUBLIC_HTTP_BASE_URL` legyen például `https://stream.example.hu`
- A `PUBLIC_RTMP_BASE_URL` legyen például `rtmp://stream.example.hu/live`
- TLS lezárás történhet Nginx-ben vagy külső reverse proxyban
- OBS Media Source használatnál a producer a domaines `/live/...` és `/delay/...` linkeket használja

## Debian 12 + Traefik deploy

Ha a szerver közös Docker host Traefikkel, használd a [DEPLOY.md](/Users/jandl.david/Developer/stream-delay-server/DEPLOY.md:1) és a [docker-compose.prod.yml](/Users/jandl.david/Developer/stream-delay-server/docker-compose.prod.yml:1) fájlokat.

Ebben a modellben:

- Traefik szolgálja ki a `https://dev-webcam.jandldavid.hu` domaint
- az app saját Nginx service-e csak `127.0.0.1:18081` portra bindel
- az RTMP ingest publikus marad a `1935` porton
- a tartós adatok a `/srv/data/cs2-webcam-delay` könyvtárba kerülnek

## Megjegyzések

- A delayed endpoint OBS kompatibilis HLS playlistet ad vissza.
- A pontos szinkron a HLS fragment méretétől és a lejátszó pufferelésétől is függ, ezért a valós késés jellemzően `delay + néhány másodperc`.
- A régi HLS szegmensek törlését az SRS `hls_cleanup on` és a sliding window biztosítja, így a tárhelyhasználat nem nő végtelenre.
