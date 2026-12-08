# Contributing

Use the development setup in the [README](README.md). Follow the existing
Go and TypeScript conventions and keep changes scoped. Add coverage for
behavior changes and run the repository checks before opening a pull request.

For deployment or agent changes, include verification using a dedicated
Compose project and disposable Docker workloads. Document any checks you
could not run. Keep passwords, certificates, agent state, and database
archives out of commits and issue reports.

Use private reporting for security vulnerabilities through the repository's
security advisory interface when available. For other issues, include
ContainerWatch versions, the deployment mode, and steps to reproduce a
problem. Redact credentials and sensitive infrastructure details.
