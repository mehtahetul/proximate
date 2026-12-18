# The official Postgres image plus PostGIS. Built by us so that the same file
# works on an Apple Silicon Mac (arm64) and an Intel server (amd64).
FROM postgres:17-bookworm
RUN apt-get update \
 && apt-get install -y --no-install-recommends postgresql-17-postgis-3 \
 && rm -rf /var/lib/apt/lists/*