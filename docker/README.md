# Nina's persona in Docker

`context.sh OUT` makes the Docker context, `Dockerfile` the image, and `smoke.sh IMAGE [PLUGIN...]` tests it with no key.
A tag `v*` does all three in `.github/workflows/release.yml`, and publishes `ghcr.io/nina-ai-dev/nina` only if the smoke
test passes. Each tag needs its notes in `notes/TAG.md`, with the known limits. Never publish a local context: it names
the folders it was built in.
