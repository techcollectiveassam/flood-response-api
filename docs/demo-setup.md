# Demo Environment Setup

`make demo-setup` populates an already-running Flood Response API database with a realistic, historical demo of the Assam floods of 2022. It is a **seed-only** command: it does not create `.env`, start containers, apply migrations, or change application code.

The demo is intended for local development, demos, screenshots, and frontend work. Every seeded row is marked as demo data, and re-running the command is safe.

## What gets seeded

| Entity | Count | Notes |
| --- | --- | --- |
| Disaster | 1 | `[DEMO] Assam Floods 2022`, status `resolved`, 13 May – 15 July 2022 |
| Affected areas | 8–9 | Real Sentinel-1 flood polygons clipped to Assam districts |
| Affected-area reports | 1–5 per area | Synthetic reporters, locations inside the area, historical timestamps |
| SOS requests | 28–34 | Points inside affected areas, mixed statuses and report counts |
| Relief request categories | 6 | `food`, `water`, `medical`, `shelter`, `boat`, `other` |
| Relief requests | 32–38 | Points inside affected areas, all categories, mixed urgency/status |
| Command center | 1 | `[DEMO] Assam State Emergency Operations Centre` |

All display names and descriptions include `[DEMO]` where the schema has a display field. Relief requests use `created_by = demo-setup:assam-2022`, and relief categories carry `metadata.demo = true`.

The current schema and API do not include organizations, users/auth, shelters, rescue operations, resources, or volunteers, so this command does not seed them.

## Demo credentials

**There are none.** The API currently has no authentication, user accounts, or roles, so no demo login is required or possible. Do not expose a demo instance to the public as if it were authenticated.

## Prerequisites

1. Docker and Docker Compose are installed.
2. `.env` exists (copy it from `.env-example` if needed).
3. The stack is running:

   ```bash
   make up
   ```

4. Migrations have been applied:

   ```bash
   make migrate-up
   ```

5. Optionally verify the API is healthy:

   ```bash
   curl http://localhost:8080/health
   ```

`make demo-setup` assumes the database and app containers are already running. If the required tables or the PostGIS extension are missing, it stops and tells you to run `make migrate-up`.

## Usage

```bash
make demo-setup
```

Example output:

```text
loaded 13549 flood polygons from EOS-RS_20220621_FPM_S1_India_Floods_v0.3_shp.shp (10238 intersect Assam districts)
demo setup complete
  dataset: assam-2022 (2022.06.21-eos-rs-v1)
  disaster: [DEMO] Assam Floods 2022
  disaster ref_id: fccc7a44-d21a-58e6-9b99-420933795234
  window: 2022-05-13T00:00:00Z to 2022-07-15T23:59:59Z
  affected areas: 9
  affected-area reports: 40
  SOS requests: 29
  relief requests: 33
  relief categories: 6
  command centers: 1
  source: https://data.humdata.org/dataset/1b40edc8-0a30-407b-be3c-7111e8e7c7f2/resource/5700017a-3153-4ac5-bc30-7e7419fe5770/download/eos-rs_20220621_fpm_s1_india_floods_v0.3.zip
  source sha256: 7eec1bfd8eb3827d03da9174f84a5a0b5e9959c3c1d40990b0e76854ea5b79cb
  seed sha256: 775880756ceac0dbc335d5575cf5f73d4a3a9acd59c3978c7267c48785429f92

Set VITE_DISASTER_REF_ID to the disaster ref_id above to open the demo in the web app.
Try: GET /api/v1/disasters/fccc7a44-d21a-58e6-9b99-420933795234/command-center
```

Counts can differ if the dataset or generation settings change. The IDs are deterministic for a given dataset and manifest.

### Using the printed `ref_id`

The demo disaster is historical and `resolved`, not an active incident. Use its `ref_id` directly rather than searching for the newest active disaster.

```bash
REF_ID=fccc7a44-d21a-58e6-9b99-420933795234

curl "http://localhost:8080/api/v1/disasters/${REF_ID}"
curl "http://localhost:8080/api/v1/disasters/${REF_ID}/command-center"
curl "http://localhost:8080/api/v1/affected-areas?limit=100"
curl "http://localhost:8080/api/v1/sos?limit=100"
```

Relief requests are fetched by their own `ref_id`; find one with:

```bash
docker compose exec -T db psql \
  -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
  -c "SELECT ref_id, description FROM relief_requests ORDER BY id DESC LIMIT 5"
```

For the web app, set:

```bash
VITE_DISASTER_REF_ID=<printed disaster ref_id>
```

### Remove demo data only

Delete tracked demo rows without reseeding:

```bash
make demo-remove
```

This uses the `demo_records` bookkeeping table, so it does not touch non-demo rows. It also works without downloading the source archive.

### Dry run

Validate the manifest, download, checksum, and shapefile processing without touching the database:

```bash
make demo-setup DEMO_ARGS=--dry-run
```

## Data sources and licenses

### Flood polygons

- **Dataset:** EOS-RS Sentinel-1 Flood Proxy Map, India, 21 June 2022 (v0.3)
- **Publisher:** Earth Observatory of Singapore – Remote Sensing Lab (EOS-RS), distributed by the Humanitarian Data Exchange (HDX)
- **Dataset page:** <https://data.humdata.org/dataset/eos-rs-india-floods-jun-2022>
- **Direct asset:** `eos-rs_20220621_fpm_s1_india_floods_v0.3.zip`
- **SHA-256:** `7eec1bfd8eb3827d03da9174f84a5a0b5e9959c3c1d40990b0e76854ea5b79cb`
- **License:** CC BY
- **Attribution:** Contains modified Copernicus Sentinel data (2022), processed by ESA and analysed by the Earth Observatory of Singapore – Remote Sensing Lab (EOS-RS).

The source archive is downloaded once, verified against the pinned SHA-256, and cached in `.demo-cache/` (gitignored). The nested shapefile zip is read in memory; no source geometry is committed to this repository.

The 21 June 2022 snapshot primarily shows flooding in western and central Assam, so the demo contains 8–9 affected areas rather than one for every district. This is expected.

### District boundaries

- **Source:** DataMeet community maps, Assam district boundaries (Census 2011 base)
- **Repository:** <https://github.com/datameet/maps>
- **License:** CC BY 2.5 India

The district GeoJSON is vendored in `internal/demo/datasets/assam-2022/` so clipping works offline and does not depend on a live boundary service.

### Synthetic content

Reports, SOS messages, relief requests, reporter names, phone numbers, and the command-center contact details are fictional and illustrative. Phone numbers use the fictional `12345 00001` through `12345 99999` pattern, and email addresses use the `.invalid` domain. They do not represent real people or organizations.

## Configuration

### CLI flags

| Flag | Default | Purpose |
| --- | --- | --- |
| `--dataset` | `assam-2022` | Embedded demo dataset key |
| `--data-url` | manifest URL | Override the source archive URL; requires `--sha256` |
| `--sha256` | manifest SHA-256 | Expected source checksum for a URL override |
| `--cache-dir` | `.demo-cache` | Download cache directory |
| `--remove` | `false` | Delete tracked demo rows without reseeding |
| `--reset` | `false` | Delete tracked demo rows, then reseed |
| `--dry-run` | `false` | Validate/download without database writes |
| `--force` | `false` | Allow seeding when `APP_ENV=production` |

Pass flags through `make` with `DEMO_ARGS`, for example:

```bash
make demo-setup DEMO_ARGS="--dataset assam-2022 --dry-run"
```

### Environment overrides

| Variable | Default | Purpose |
| --- | --- | --- |
| `DEMO_DATASET` | `assam-2022` | Dataset key |
| `DEMO_CACHE_DIR` | `.demo-cache` | Download cache directory |
| `DEMO_DATA_URL` | manifest URL | Source URL override (requires `DEMO_DATA_SHA256`) |
| `DEMO_DATA_SHA256` | manifest SHA-256 | Source checksum override |
| `APP_ENV` | `development` | Used by the production guard |

The command loads `.env` itself when run inside the app container, but Docker Compose environment variables take precedence.

### Cache layout

```text
.demo-cache/
└── assam-2022/
    └── <sha256>/
        └── source.zip
```

A cached archive is re-hashed before every use. Downloads go to `source.zip.part` and are renamed only after the checksum matches, so an interrupted download cannot be mistaken for a valid cache entry. Corrupt entries are removed and downloaded again. A remote URL override is rejected unless a SHA-256 is supplied.

To clear the cache, delete `.demo-cache/` (or just the dataset directory). The next run downloads the archive again. Once cached, the command can run without network access.

## Idempotency, reset, and safety

- All database writes happen in one transaction.
- A PostgreSQL advisory lock prevents two concurrent demo-setup runs from racing.
- The current `source_sha256` and `seed_sha256` are recorded in `demo_datasets`; every inserted row is recorded in `demo_records`.
- Re-running the same dataset is a no-op and prints `already applied`.
- If the manifest, districts, places, or source checksum changed, the command stops and asks you to run `make demo-reset`. It will not silently overwrite previously seeded rows.
- `--remove` deletes only rows recorded in `demo_records` and leaves the database without demo data. Non-demo rows are never deleted or updated.
- `--reset` deletes only rows recorded in `demo_records`, then reseeds. Non-demo rows are never deleted or updated.
- Rolling back the bookkeeping migration with `make migrate-down` also deletes tracked demo rows before dropping `demo_records` and `demo_datasets`, so demo data is not left orphaned in application tables. Do not use `make migrate-down` as a general data-cleanup command; it only reverses the most recent migration.
- The command refuses to run when `APP_ENV=production` unless `--force` is passed. The override exists for disposable production-like environments; use it deliberately.
- Invalid affected-area geometries and unexpected row counts abort the transaction before commit.

`make demo-reset` is the normal way to pick up a changed dataset or start the demo over. To remove the demo data without reseeding, use `make demo-remove`:

```bash
make demo-reset   # remove and reseed
make demo-remove  # remove only
```

## Testing

Unit tests run with the rest of the Go suite:

```bash
make test
```

The isolated demo integration test runs against its own compose project and volume:

```bash
make demo-e2e
```

It applies migrations, starts the API, seeds the demo, checks row counts, verifies that a second run is a no-op, inserts a non-demo sentinel disaster, resets and reseeds the demo, confirms the sentinel survived, smoke-tests the API, then removes the demo data and confirms that only demo rows were deleted. The project is torn down afterward. The first run needs network access to fetch the 18 MB source archive; later runs reuse `.demo-cache/`.

`make demo-e2e` is not part of `make verify`.

## Adding another dataset

Demo datasets are data, not code branches. Add a directory under `internal/demo/datasets/<key>/` containing:

```text
manifest.json
districts.geojson
places.json
```

The manifest describes the disaster, source archive and checksum, district/place file names, severity thresholds, synthetic generation ranges, and attribution. The GeoJSON must be a `FeatureCollection` of `Polygon`/`MultiPolygon` features with a district name property. `places.json` must reference districts that exist in the GeoJSON.

Then run:

```bash
make demo-setup DEMO_ARGS="--dataset <key>"
```

The embedded dataset is discovered at compile time. The seed logic, deterministic IDs, cache verification, and reset bookkeeping are shared. A source in a different archive/shapefile layout would require a new reader, but the database seed flow stays the same.

## Troubleshooting

| Symptom | Cause | Fix |
| --- | --- | --- |
| `service "app" is not running` | The dev stack is down | `make up` |
| `DATABASE_URL is required` | Ran the binary outside the container without env | Use `make demo-setup` |
| `database schema is not ready` / PostGIS missing | Migrations not applied | `make migrate-up`, then retry |
| `downloading dataset ...` fails or times out | No network, proxy issue, or HDX outage | Check connectivity; retry; reuse an existing cache |
| `checksum mismatch` | Upstream data changed or cache is corrupt | Delete `.demo-cache/<dataset>`, retry; do not bypass verification |
| `dataset changed` | Manifest or source checksum differs from the applied seed | `make demo-reset` |
| `no district has at least ... hectares` | Source archive/boundary mismatch | Verify `--data-url` and `--sha256`, clear the cache, retry |
| `permission denied` creating cache | Cache path is not writable | Set `DEMO_CACHE_DIR` to a writable path |
| `refusing to seed demo data with APP_ENV=production` | Production guard | Pass `--force` only if the environment is disposable |
| Command center returns 404 | Disaster is historical/resolved, not active | Query using the printed `ref_id` |
| Fewer affected areas than expected | The 21 June 2022 snapshot only covers part of Assam | Expected; see the data sources section |
| Reset fails with a foreign-key error | Non-demo rows reference tracked demo rows | Remove those references, then retry |

The demo command never truncates tables and never deletes rows by name. If a reset fails, the transaction rolls back, leaving the existing demo data intact.
