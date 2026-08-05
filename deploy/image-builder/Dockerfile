ARG BASE_IMAGE
FROM ${BASE_IMAGE}

ARG E2FSPROGS_VERSION
ARG NARTCTL_ARCH
ARG NARTCTL_COMMIT
ARG NARTCTL_VERSION

RUN apt-get update \
	&& apt-get install --yes --no-install-recommends "e2fsprogs=${E2FSPROGS_VERSION}" \
	&& rm -rf /var/lib/apt/lists/*

COPY --chmod=0555 nartctl-image-builder /usr/local/bin/nartctl-image-builder

LABEL org.nartctl.format="nartctl-image-builder-v1" \
	org.nartctl.name="nartctl-image-builder" \
	org.nartctl.version="${NARTCTL_VERSION}" \
	org.nartctl.commit="${NARTCTL_COMMIT}" \
	org.nartctl.os="linux" \
	org.nartctl.arch="${NARTCTL_ARCH}"

USER 0:0
ENTRYPOINT ["/usr/local/bin/nartctl-image-builder"]
