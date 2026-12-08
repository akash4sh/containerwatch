# Release procedure

Run the repository checks and verify the production smoke procedure in the
[production guide](PRODUCTION.md). Choose a version tag such as `v1.0.0`
and keep published tags and assets immutable. Review the commit and
release notes before publishing.

Run `scripts/build-release.sh v1.0.0` from the tagged checkout. The script
produces Linux AMD64 and ARM64 agent binaries, versioned backend and
frontend image archives for the build host's architecture, and
`SHA256SUMS`. Verify with `sha256sum -c SHA256SUMS` from the artifact
directory. The image archives can be loaded with `docker load`. They
can be distributed through a registry managed by the operator.

The GitHub **Release artifacts** workflow is manually dispatched against an
existing tag. The default builds CI artifacts. A maintainer may explicitly
select publication to create a GitHub release using the same assets and
GitHub-generated notes. Existing releases are preserved. The workflow does
not push to a container registry.
