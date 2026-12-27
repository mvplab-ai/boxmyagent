# Build via build.sh with a reviewed, digest-pinned Debian or Ubuntu image.
ARG BASE
FROM ${BASE}
COPY ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY install.sh /usr/local/lib/boxmyagent/install.sh
RUN /bin/sh /usr/local/lib/boxmyagent/install.sh
COPY boxmyagent-guest /usr/local/bin/boxmyagent-guest
USER 65532:65532
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/boxmyagent-guest"]
