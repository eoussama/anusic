# Contributing to Anusic

Thank you for your interest in contributing to **Anusic**! We appreciate your help in making the project better.

Before you start contributing, please take a moment to review this guide, which outlines the process for contributing and the community guidelines we follow.

## Code of Conduct

We have a [Code of Conduct](CODE_OF_CONDUCT.md) that we expect all contributors to adhere to. Please read it and make sure you understand and follow it in all your interactions within our project.

## Getting Started

- If you are new to our project, please review our [README](README.md) for an overview of the project and how to get started.

- Check our [Issues](https://github.com/eoussama/anusic/issues) to find tasks that need assistance or to report any bugs or feature requests.

- Anusic serves data from [AnimeThemes](https://animethemes.moe). Missing or wrong themes should be reported to AnimeThemes, not here.

- For security vulnerabilities, do **not** open an issue. Follow the [Security Policy](SECURITY.md) instead.

## Development Environment

1. Install [Go](https://go.dev/dl/) 1.27.5 or later. That is the only requirement.

   If you would rather not install Go, use the [dev container](.devcontainer/devcontainer.json) instead. Open the repository in VS Code with the [Dev Containers](https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.remote-containers) extension and run **Dev Containers: Reopen in Container**, using Podman or Docker. With Podman, first set `"dev.containers.dockerPath": "podman"` in your VS Code user settings. You can also open the repository in [GitHub Codespaces](https://github.com/features/codespaces), without installing anything.

2. Start the API, which syncs the catalog from AnimeThemes on its first run:

   ```bash
   go run ./src
   ```

3. Before opening a pull request, run the same checks as CI:

   ```bash
   gofmt -l .
   go vet ./...
   go test ./...
   go run golang.org/x/vuln/cmd/govulncheck@latest ./...
   ```

## API Reference

The OpenAPI 3.1 document of the API is generated from the code, so there is no spec to edit by hand:

- Routes are documented in the route table of [`api.go`](src/internal/api/api.go): summary, description, parameters, and responses.
- Response fields are documented with struct tags on their Go types, such as the models in [`model.go`](src/internal/catalog/model.go): `doc` for the description, plus `example`, `enum`, and `format`. Fields without `omitempty` are documented as required.
- The tests in [`openapi_test.go`](src/internal/api/openapi_test.go) send a request to every route and check that each status and body matches the document. CI also lints it with [Redocly](https://redocly.com/docs/cli).

A running instance serves the document at `/api/openapi.json`. Every push to `master` that changes `src/` or `docs/` regenerates it, versioned after the latest tag, and publishes the reference to GitHub Pages, rendered by [Scalar](https://scalar.com) in [`docs/index.html`](docs/index.html).

To preview the reference locally, generate the document, then serve `docs/` with any static file server:

```bash
go run ./src/cmd/openapi -server http://localhost:8000 -o docs/openapi.json
python3 -m http.server -d docs 8080
```

Then open http://localhost:8080. Opening `index.html` directly from disk does not work.

Scalar is pinned to an exact version with an integrity hash. To upgrade it, change the version in `docs/index.html` and replace the `integrity` value with the output of:

  ```bash
  curl -s https://cdn.jsdelivr.net/npm/@scalar/api-reference@<version>/dist/browser/standalone.js | openssl dgst -sha384 -binary | openssl base64 -A
  ```

  Prefix the result with `sha384-`. Prefer a release that is at least a couple of weeks old.

## How to Contribute

1. Fork the repository to your GitHub account.

2. Create a new branch for your contribution:

   ```bash
   git checkout -b feat/your-feature-name
   ```

3. Make your changes, keeping each commit focused on a single concern.

4. Commit your changes with a clear, descriptive message:

   ```bash
   git commit -m "feat: add your feature"
   ```

5. Push the branch to your fork:

   ```bash
   git push origin feat/your-feature-name
   ```

6. Open a pull request against the `master` branch and fill out the pull request template.

## Pull Request Guidelines

- Link the issue your pull request addresses, if any.
- Keep pull requests small and focused; split unrelated changes into separate pull requests.
- Keep the v1 API backward compatible: add fields, but do not rename or remove them.
- Document the routes and fields you add, as described in [API Reference](#api-reference).
- Update the documentation when your change affects behavior or usage.
- Be responsive to review feedback.

## Releasing

Pushing a version tag on `master`, such as `v0.2.1`, publishes the image to Docker Hub as `eoussama/anusic-api`, tagged `0.2.1` and `latest`, through the [Release workflow](.github/workflows/release.yml). It needs the `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` repository secrets.

```bash
git tag v0.2.1
git push origin v0.2.1
```
