# Load check

Two [k6](https://k6.io) scripts to see how an instance behaves under load before opening
it to more people. Run them against your own instance, at a quiet hour: they load the
whole machine, not only CVOps.

## The rendering engine

Rendering is the expensive part. `engine.js` calls the engine directly from inside its
network, ramping up to `PEAK` concurrent conversions (default 16):

```sh
cd /path/to/cvops   # the folder with compose.yaml
docker run --rm -i --network "$(basename "$PWD")_engine" -e PEAK=16 \
  grafana/k6 run - < /path/to/engine.js
```

Watch `docker stats` meanwhile. Requests per second at the point where the duration
starts to climb is the engine's capacity; memory per worker sizes `WORKER_CONCURRENCY`
(the worker needs about 1 GiB per concurrent export, ADR-011).

## Visitors and signed-in users

`web.js` goes through the reverse proxy, as browsers do. Visitors load the landing page
and its assets; with `SESSION`, the `cvops_session` cookie of a test account, signed-in
users also read their CVs. Writes are left out: each user's writes are rate-limited.

```sh
docker run --rm -i -e BASE_URL=https://cv.example.org -e PEAK=100 -e SESSION=... \
  grafana/k6 run - < web.js
```

The thresholds fail the run if more than 1% of requests fail or the 95th percentile
exceeds 800 ms.
