# agweather

Get daily rainfall and reference evapotranspiration (ETo) by location. Compare sources, inspect gaps and save observations with their provenance.

## Install with Homebrew

```sh
brew install dl-alexandre/tap/agweather
agweather version
```

Prebuilt binaries support macOS and Linux on arm64 and x86-64.

## Build from source

The CLI uses the [standalone agweather-go library](https://github.com/dl-alexandre/agweather-go). It uses no SQLite or C libraries. Build with Go 1.26 or newer from this directory.

```sh
make build
make test
export PATH="$PWD/build:$PATH"
```

## Try Smith River without an API key

```sh
agweather stations list
agweather stations nearby --lat 41.8946 --lon -124.1650
agweather rainfall --location smith-river --days 7
agweather compare --location smith-river --metric precipitation --days 30 --save rain.json
agweather show rain.json
```

The default is seven full days ending yesterday in fixed Pacific standard time (UTC−08). Use inclusive `--start` and `--end` dates or `--days` with an optional `--end`. The maximum is 366 days. Use `--format json` for machine-readable output. A new `--save` file contains the report, individual measurements, station metadata and warnings. Existing files are protected. The `show` command works entirely offline.

### How readings are selected

- Rainfall prefers usable CIMIS station readings, including measured zero. For missing, invalid or incomplete observations, it uses the site's [CDEC](https://cdec.water.ca.gov/dynamicapp/staMeta?station_id=DR2) cumulative tipping bucket sensor 16. CDEC can cover an entire period without CIMIS. Each day needs 25 unflagged, nondecreasing hourly readings from midnight through the following midnight. Gaps and resets leave the amount unknown.
- Rain comparisons add [NOAA daily summaries](https://www.ncei.noaa.gov/support/access-data-service-api-user-documentation). Smith River uses NOAA station US1CADN0006, which represents [CoCoRaHS CA-DN-6](https://dex.cocorahs.org/stations/CA-DN-6). This is one gauge. The observation day can differ from a midnight-to-midnight day, so these readings only appear for comparison. Trace rainfall is labeled separately.
- ETo prefers the local CIMIS station and uses [Spatial CIMIS](https://cimis.water.ca.gov/spatial/spatial-overview) at the site's coordinates for gaps. JSON distinguishes station calculations from modeled estimates.
- Amounts are in millimeters. A missing value is `null`. A period with any uncovered day has no total. If a provider fails, check warnings for details. If all requested providers fail the command exits with an error.

## Use CIMIS and estimate irrigation

Set `CIMIS_APP_KEY` in the environment for CIMIS station data and spatial estimates. The following crop coefficient and effective rainfall are examples.

```sh
agweather eto --location smith-river --days 7
agweather compare --metric eto --location smith-river --days 7
agweather irrigation --location smith-river --days 7 --kc 0.85 --effective-rainfall-mm 4
```

Net irrigation need is the larger of zero and reference ET times the crop coefficient minus effective rainfall. The estimate requires complete ETo coverage. Supply the effective rainfall for the full period separately from gauge totals.

## Configure another location

```sh
agweather stations list --format json > sites.json
agweather --catalog sites.json stations nearby --lat 41.89 --lon=-124.16
```

Edit the exported array to define sites by unique name and decimal coordinates. Each site accepts one station per provider. Use a numeric CIMIS ID as a string, a three-character CDEC ID with hourly RAINTIP, and/or an eleven-character NOAA GHCN ID. Set the name and coordinates of each gauge. The site coordinates determine the Spatial CIMIS point. The custom catalog replaces the built-in [Smith River catalog](https://github.com/dl-alexandre/agweather-go/blob/v0.1.0/sites.json). Nearby searches rank stations in the selected catalog only.
