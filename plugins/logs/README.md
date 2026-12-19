# Logs

Install **Logs** in **Settings → Plugins** on the server that runs the stack.
Choose one of the setups below. Without Logs, **View logs** uses Compose and
no additional containers run.

## Collect with Docker

1. Copy the **Compose project** name from **Stack**. It can differ from the
   name you gave the stack.
2. In the plugin settings, enable **Run VictoriaLogs and Vector with Docker**.
   Add the project names to collect and exclude any sensitive services.
3. Set retention and the disk target, then save. The first start downloads
   the two upstream images. Check the plugin status if startup fails.

Use a trusted local Docker engine with Compose and `/var/run/docker.sock`.
**Docker socket access gives Vector control of the host**, even with the
read-only bind mount. The store listens on a random loopback port without
authentication. Local processes and full workspace viewers can read logs.
Only collect projects appropriate for those readers. A dashboard-only
connection can read counts, never messages or events.

Vector reads stdout and stderr for selected Compose projects. It recognizes
JSON `message` or `msg`, `level` or `severity` and preserves other structured
fields. Lines matching [common credential patterns](../../pkg/pluginsdk/logging/redact.go)
are replaced before storage. Redaction is best effort. Keep secrets out of
application logs.

Defaults are seven days and a 2 GiB target. VictoriaLogs removes old daily
partitions, so budget extra space for current writes. Disabling the plugin
stops the managed containers and keeps their Docker volume. Changing the
project list or exclusions hides those records and stops new collection for
them. Existing records stay in storage until retention removes them.

## Connect to an existing store

Leave managed collection off. Set the VictoriaLogs base URL and, if needed,
a bearer token. Use HTTPS for remote hosts. Plain HTTP works on loopback.
The server sends the token only to the configured address and refuses
redirects. Keep ingestion, retention and access controls on the existing
instance. Consider a read-only endpoint restricted to the intended projects.

The adapter uses the [query and hits endpoints](https://docs.victoriametrics.com/victorialogs/querying/).
Each record needs the Compose project name in `project`, the service name in
`service`, the timestamp in `_time` and the message in `_msg`. For full filtering,
supply `container`, lowercase `level` and structured values as `fields.<key>`.
For example, filter by `request_id` to match `fields.request_id`. See the
[Vector transform](server/managed/normalize.vrl) for the managed format.

## Investigate an incident

- Open **Logs** or choose **View logs** on a service. Add more services to
  see a combined timeline. Turn off **Open View logs in Logs** to keep
  Compose as the default.
- Search messages or use **Filters** for a container and an exact field
  value. Click or drag across the chart to zoom. With a keyboard, use the
  arrow keys and Enter. The chart counts matching container lines. Red
  segments count errors and fatal messages.
- **Events** controls how changes line up with volume. Choose **Labelled rows**
  for a track per event type or **Compact** for a single track with dashed
  guides. The chart style is saved on this device. Use the checkboxes
  to choose event types by source for each stack. **Show context** hides
  all events temporarily without clearing those choices.
- Select a marker to pause live updates, see the line and error counts for
  its interval and centre the log list on that event. Highlighted lines
  fall in the same interval. A numbered pin groups nearby events. Pick a
  specific event in the list to move the guide to its exact time. **Zoom to
  interval** narrows the search to the highlighted bar.
- Select a line to inspect fields, see multiline messages and filter by
  a value. **Jump to event** opens four minutes before and one minute after
  a recent event. Branch and commit snapshots describe the last reported
  change, which can differ from the code in an image. The current checkout
  is labelled separately.
- **Go live** follows new matches while the page is visible. It checks every
  three seconds. Scroll back or inspect a line to pause. **Resume live**
  catches up to the present. Searches span up to seven days and show at most
  1,000 container lines or 4 MiB of results. Busy streams may skip lines
  between updates. Zoom in or filter to investigate a burst.
- **Views** saves a search locally. **Copy view** includes filters and the
  time interval, without the stack ID, logs or connection details. Check
  filters for sensitive text before sharing. Recipients select their stack
  and paste into **Views**.

## Extend or upgrade

Any plugin can [provide log records or timeline markers](../../docs/plugins/core-api.md#log-sources).
The host reads those records on demand from each running source. They follow
that source’s retention and are never copied to the container log store.
Set `marker` to a short display label such as `"Cache flush"` to put an
event on the chart. Ordinary plugin records remain searchable even when
their source’s events are hidden. A reader for another platform can use the same host API and `service.logs`
placement. This viewer keeps storage-specific code behind `logStore` in
[query.go](server/query.go). A new adapter implements search and bucket counts
without changing sources, saved views or UI filters.

Use the unmodified upstream images. Change the tag and multi-platform
manifest digest together in [compose.yaml](server/managed/compose.yaml). Dependabot
checks this directory weekly. Keep the `deps(logs):` prefix when squashing
image updates so Release Please publishes a plugin patch under **Dependencies**.
Review the upstream release notes and run the integration test on a disposable
Docker host with socket access.

```sh
go test -tags=integration -count=1 ./plugins/logs/server
```

The test validates the Vector configuration, writes synthetic logs, checks
project and service selection, redaction, filtering and error counts, then
restarts both services and verifies that history survives. It removes its
test containers and volume. CI runs this check on changes to the pipeline.
