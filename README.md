<p align="center"><img src="docs/logo.svg" alt="Anusic logo" width="120" /></p>
<h1 align="center">Anusic</h1>
<p align="center">An API for anime opening and ending themes.</p>

<p align="center">
    <img src="https://img.shields.io/github/v/tag/eoussama/anusic" alt="Latest tag" />
    <img src="https://img.shields.io/github/license/eoussama/anusic" alt="License" />
    <img src="https://img.shields.io/github/languages/code-size/eoussama/anusic" alt="Code size" />
    <img src="https://img.shields.io/github/actions/workflow/status/eoussama/anusic/ci.yml?branch=master&label=CI" alt="CI" />
    <a href="https://hub.docker.com/r/eoussama/anusic-api"><img src="https://img.shields.io/docker/pulls/eoussama/anusic-api" alt="Docker pulls" /></a>
</p>

## Description

Anusic serves anime opening, ending, and insert themes, with links to their videos and audio, over a simple JSON API.

The catalog comes from [AnimeThemes](https://animethemes.moe), the community-maintained successor of the [r/AnimeThemes](https://www.reddit.com/r/AnimeThemes/) wiki. Anusic syncs it through the [AnimeThemes GraphQL API](https://api-docs.animethemes.moe) once a day, keeps it in memory, and persists it to disk, so the API answers instantly and keeps working when AnimeThemes is unreachable.

## API

The full API reference, with an interactive console, is published at **[ouss.es/anusic](https://ouss.es/anusic/)**. Its OpenAPI document is generated from the code, so it always matches what the server does, and every running instance serves it at `/api/openapi.json`.

Every response is wrapped in the same envelope:

```json
{ "status": 200, "hasError": false, "data": {} }
```

Errors carry a name and a description instead of data:

```json
{ "status": 404, "hasError": true, "error": { "name": "AnimeNotFound", "description": "ID 0 does not match any Anime title" } }
```

| Route | Description |
| --- | --- |
| `GET /api` | Information about the service. |
| `GET /api/v1/anime` | All anime, without their themes. |
| `GET /api/v1/anime?name=titan` | Anime whose name or alternative names contain all the given words, in order. |
| `GET /api/v1/anime?year=2003,2017` | Anime released in any of the given years. |
| `GET /api/v1/anime?name=titan&year=2013,2019` | Both filters combined. |
| `GET /api/v1/anime/:id` | An anime and its themes, by [MyAnimeList](https://myanimelist.net) ID. |
| `GET /api/v1/franchises` | All franchises, without their anime. |
| `GET /api/v1/franchises?name=titan` | Franchises whose name, or the name of one of their anime, contains all the given words, in order. |
| `GET /api/v1/franchises/:slug` | A franchise and its anime, such as `/api/v1/franchises/gundam`. |
| `GET /api/v1/songs/:id/lyrics` | The lyrics of a song, by the `songId` of its themes. |
| `GET /api/openapi.json` | The OpenAPI 3.1 document of the API. |
| `GET /healthz` | Health check, with the size, age, and staleness of the catalog. |

Until the first sync completes, the anime, franchise, and lyrics routes answer with `503 CatalogNotReady`.

### Health

`GET /healthz` reports the state of the catalog, outside of the usual envelope:

```json
{ "status": "ok", "ready": true, "stale": false, "anime": 5021, "syncedAt": "2026-11-30T14:00:00Z" }
```

- `ready` is `false` until the first sync completes.
- `stale` turns `true` when the last successful sync is older than `ANUSIC_STALE_AFTER`, twice the sync interval by default, which is two days. It usually means AnimeThemes has been unreachable, or has changed its API in a way Anusic needs to be updated for.

The status code stays `200` either way, since a stale catalog is still served. This keeps container hosts from restarting Anusic over something a restart cannot fix. To be alerted, point an uptime monitor at `/healthz` with a keyword check on `"stale":false`.

### Anime

```json
{
  "id": 1,
  "name": "Cowboy Bebop",
  "year": 1998,
  "slug": "cowboy_bebop",
  "season": "SPRING",
  "format": "TV",
  "cover": "https://...",
  "franchises": ["cowboy_bebop"],
  "collections": [
    {
      "name": "Original Japanese Version",
      "themes": [
        {
          "name": "Tank!",
          "type": 0,
          "order": 1,
          "version": 1,
          "episodes": ["1-25"],
          "isNSFW": false,
          "hasSpoilers": false,
          "artists": ["The Seatbelts"],
          "sources": [
            {
              "link": "https://v.animethemes.moe/CowboyBebop-OP1.webm",
              "format": "webm",
              "resolution": "720",
              "hasLyrics": false,
              "isTransition": false,
              "isOver": false,
              "tags": ["BD"],
              "audio": "https://a.animethemes.moe/CowboyBebop-OP1.ogg"
            }
          ]
        }
      ]
    }
  ]
}
```

- `type` is `0` for openings, `1` for endings, and `2` for insert songs.
- `collections` group themes by release, such as an English version. Themes of the original release are in the `Original Japanese Version` collection.
- `franchises` lists the slugs of the franchises the anime belongs to, if any.
- `songId` identifies the song of a theme, to get its [lyrics](#lyrics).
- `slug`, `season`, `format`, `cover`, `franchises`, `artists`, `songId`, and `audio` were added in 0.2.0. Every other field is unchanged from 0.1.0.
- Anime are identified by their MyAnimeList ID. When AnimeThemes splits a MyAnimeList entry in several parts, they are merged into one anime. The handful of anime that are not on MyAnimeList are left out.

### Franchises

Franchises, such as Gundam or Fate, group related anime. They come from AnimeThemes series, and are identified by their slug.

```json
{
  "slug": "shingeki_no_kyojin",
  "name": "Shingeki no Kyojin",
  "animeCount": 14,
  "anime": [
    {
      "id": 16498,
      "name": "Shingeki no Kyojin",
      "altNames": ["Attack on Titan", "進撃の巨人"],
      "year": 2013,
      "slug": "shingeki_no_kyojin",
      "season": "SPRING",
      "format": "TV",
      "cover": "https://...",
      "franchises": ["shingeki_no_kyojin"]
    }
  ]
}
```

- `anime` lists the anime of the franchise, from the oldest to the newest, in the same form as `GET /api/v1/anime`. Only the first of the 14 is shown above. The list of franchises omits it.
- Searching with `name` also matches the names of a franchise's anime, so `?name=attack on titan` finds `shingeki_no_kyojin`. Searching for a crossover anime, such as Isekai Quartet, returns every franchise it belongs to.

### Lyrics

`GET /api/v1/songs/:id/lyrics` returns the lyrics of a song, using the `songId` given by its themes:

```json
{
  "songId": 5279,
  "instrumental": false,
  "plain": "...",
  "synced": "[00:00.45] ...",
  "source": {
    "name": "LRCLIB",
    "url": "https://lrclib.net/api/get/1038130",
    "track": "Guren no Yumiya",
    "artist": "Linked Horizon"
  }
}
```

- `plain` holds the lyrics as text, and `synced` the same lyrics timed line by line in the [LRC format](https://en.wikipedia.org/wiki/LRC_(file_format)), when available.
- Lyrics come from [LRCLIB](https://lrclib.net), a free and open lyrics database. They are only served when the title and a performer match the song exactly, since wrong lyrics are worse than none, so songs without a performer credit on AnimeThemes, about a third of them, are never looked up. Together with LRCLIB's own gaps, that means lyrics for roughly a quarter of songs, mostly the popular ones, so expect `404 LyricsNotFound` often.
- Lyrics are fetched the first time a song is requested, which can take a few seconds, then cached under `data/lyrics/`. Found lyrics are refreshed every 90 days, and misses are retried after a week, as LRCLIB keeps growing. If LRCLIB is unreachable or slow to answer, the API answers `502 LyricsSourceUnavailable`, or serves cached lyrics when it has them. A slow lookup still completes in the background, so retrying a minute later usually gets the lyrics.
- Lyrics remain the property of their respective authors.

## Configuration

Anusic reads its configuration from environment variables, or from a `.env` file in the working directory. See [`.env.example`](.env.example).

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8000` | Port the API listens on. |
| `ANUSIC_DATA_DIR` | `data` | Directory where the synced catalog is persisted. |
| `ANUSIC_SYNC_INTERVAL` | `24h` | How often the catalog is refreshed. `0` only syncs when nothing is persisted yet, or once after an upgrade that fetches more data. |
| `ANUSIC_STALE_AFTER` | Twice the sync interval | Age after which `/healthz` reports the catalog as stale. Must be longer than the sync interval. `0` disables it. |
| `ANUSIC_UPSTREAM_URL` | `https://rs.animethemes.moe/graphql` | AnimeThemes GraphQL endpoint. |
| `ANUSIC_USER_AGENT` | `anusic/<version> (+https://github.com/eoussama/anusic)` | User agent sent to AnimeThemes and LRCLIB. |

A full sync takes about a minute and a half. It is paced to stay under the AnimeThemes rate limit of 90 requests per minute, and a failed sync keeps the current catalog and retries 15 minutes later.

## Development

All you need is [Go](https://go.dev/dl/) 1.27.4 or later. Any Go from 1.21 on downloads that version by itself. The project has no other dependencies, so the commands below work on any OS, from the repository root.

Start the API on http://localhost:8000:

```bash
go run ./src
```

Run the same checks as CI:

```bash
gofmt -l .          # Lists unformatted files; format them with gofmt -w .
go vet ./...
go test ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

### Dev container (optional)

If you would rather not install Go, the repository also ships a [dev container](.devcontainer/devcontainer.json) with Go and its tools ready. Open the repository in VS Code and choose **Reopen in Container**, using Podman or Docker. With Podman, first set `"dev.containers.dockerPath": "podman"` in your VS Code user settings. You can also open it in GitHub Codespaces, without installing anything. The commands above work the same inside it.

### Container image

Build and run the container image, replacing `podman` with `docker` if that is what you use:

```bash
podman build -f infra/Containerfile -t localhost/anusic:dev .
podman compose -f infra/compose.yaml up -d
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for more.

## Deployment

Anusic is a single static binary with no dependencies beyond the Go standard library. The [container image](infra/Containerfile) runs it on a minimal, non-root [distroless](https://github.com/GoogleContainerTools/distroless) base and persists the catalog in the `/data` volume.

The image is published on Docker Hub as [`eoussama/anusic-api`](https://hub.docker.com/r/eoussama/anusic-api), a name kept from 0.1.0. Run it with Docker, or with Podman using `docker.io/eoussama/anusic-api:latest`:

```bash
docker run -d --name anusic -p 8000:8000 -v anusic-data:/data --restart unless-stopped eoussama/anusic-api:latest
```

In production, pin a version tag such as `0.2.0` instead of `latest`. See the [tags](https://hub.docker.com/r/eoussama/anusic-api/tags) for the available versions.

To build the image from source instead, use the [compose file](infra/compose.yaml):

```bash
podman compose -f infra/compose.yaml up -d
# or
docker compose -f infra/compose.yaml up -d
```

It runs anywhere that can host a container and mount a volume.

## History

Anusic started in 2020 as `anusic-api`, which scraped the r/AnimeThemes wiki. The wiki was later removed, and that version could only serve a cache frozen in late 2022. It is archived under the [`v0.1.0`](https://github.com/eoussama/anusic/tree/v0.1.0) tag.

Version 0.2.0 is a rewrite on top of AnimeThemes, the project that took over the wiki's catalog.

## Acknowledgments

The theme catalog, videos, and audio are provided by [AnimeThemes](https://animethemes.moe) and subject to its [terms of service](https://animethemes.moe/about/terms-of-service).

Lyrics are provided by [LRCLIB](https://lrclib.net), and remain the property of their respective authors.

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.
