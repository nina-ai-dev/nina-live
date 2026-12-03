# Nina's persona: her voice, character, memory and own rules, with no plugin and no home. docker/context.sh makes the
# context. /data is the person's; everything else is read-only. pulseaudio-utils: parec and pacat, her microphone and voice
# through the host's PipeWire (its socket mounted, audio.device pulse:SOURCE), where the machine has its own sound.
FROM debian:trixie-slim
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends ca-certificates libstdc++6 tzdata pulseaudio-utils && rm -rf /var/lib/apt/lists/*
COPY rootfs/ /
RUN useradd --uid 10001 --no-create-home --home-dir /data nina && mkdir -p /data && chown 10001:10001 /data
ENV HOME=/data LD_LIBRARY_PATH=/opt/nina/lib PATH=/opt/nina/bin:/usr/local/bin:/usr/bin:/bin
USER 10001:10001
VOLUME /data
EXPOSE 8770
ENTRYPOINT ["/opt/nina/bin/entrypoint.sh"]
