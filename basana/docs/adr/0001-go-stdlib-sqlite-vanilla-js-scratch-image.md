# Go standard library, SQLite, vanilla JS, a scratch image and a hand-written Google client

BAsana follows quote-register's ADR-0001: one Go binary using only the standard library (zero third-party modules), SQLite reached through the same small cgo wrapper linked statically against Alpine's `sqlite-static`, and hand-written HTML, CSS and ES-module JavaScript embedded in the binary with no frontend framework or bundler. The only build step is building the Docker image.

Two choices go beyond quote-register. The final image is `scratch` (binary, CA certificates, time-zone data, a numeric non-root user), with the health check run by the binary itself (`basana healthcheck`) because there is no shell or `wget`. And the Google integration (OAuth, Gmail, Calendar, Drive) is a thin hand-written REST client over `net/http` rather than Google's client libraries, to keep the zero-dependency rule.

## Considered Options

- Google's official Go client libraries: far less code to write, but pulls in a large dependency tree and breaks the zero-module rule that keeps the codebase readable by one person.
- Alpine as the final image (as quote-register does): gives a shell and `wget` for the health check, but is larger and was found to run as root there, against the app baseline.
- A frontend framework with a build step: familiar, but needs a bundler, a bigger toolchain and more moving parts, which the owner ruled out.

## Consequences

The Google client, JWT/OIDC verification and drag-and-drop, live updates, Gantt and the command palette are written and maintained by hand. Debugging the container needs `docker cp` or a debug image because there is no shell. Build arguments accept the baseline name `GIT_SHA` and the existing build script's `GIT_COMMIT`, plus `BUILD_TIME`.
