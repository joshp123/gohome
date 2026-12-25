# Brother Printer Plugin

Read-only maintenance and consumable telemetry from a Brother network printer's local HTTP CSV endpoint (`/etc/mnt_info.csv`).

## RPCs

- `gohome.plugins.brother.v1.BrotherService/GetPrinterStatus`: fetches current toner/drum life, page counters, duplex count, paper jams, and recent printer errors.

## Metrics

- `gohome_brother_toner_remaining_percent{model,serial}`
- `gohome_brother_drum_remaining_percent{model,serial}`
- `gohome_brother_pages_total{model,serial}`
- `gohome_brother_pages_duplex_total{model,serial}`
- `gohome_brother_average_coverage_percent{model,serial}`
- `gohome_brother_paper_jams_total{model,serial}`
- `gohome_brother_paper_jams_by_location_total{model,serial,location="tray1|inside|rear|duplex"}`
- `gohome_brother_consumable_replacements_total{model,serial,part="toner|drum"}`
- `gohome_brother_info{model,serial,node_name,firmware}`
- `gohome_brother_scrape_success`
- `gohome_brother_last_success_timestamp_seconds`

## Errors

A printer that is off or unreachable gives `scrape_success` 0 and no readings.
