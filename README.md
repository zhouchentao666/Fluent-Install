# FluentInstall

## About

FluentInstall is a modern Steam game management tool with a Fluent Design inspired interface.

You can configure the project by editing `build/config.yml`. More information about the project settings can be found here: https://wails.io/docs/reference/project-config

## Frontend

The UI is a dependency-free static site in `frontend/web` (plain HTML, CSS and JavaScript — no npm, Vite or build step):

- `index.html` loads the CSS layers and the IIFE page modules.
- `js/backend.js` is the only ES module and the only layer that touches the Wails runtime and generated bindings (`frontend/web/bindings`).
- Pages register themselves with `FI.router.register(id, { render })`; all data and actions go through `FI.backend.call(...)` and `FI.backend.on(...)`.
- The whole folder is embedded into the executable with `//go:embed all:frontend/web` and served by `application.BundledAssetFileServer`.

## Live Development

To run in live development mode, run `wails3 dev -config ./build/config.yml` in the project directory. The frontend is a dependency-free static site (plain HTML/CSS/JS) in `frontend/web` with no npm/Vite build step; it is embedded into the Go binary via `//go:embed all:frontend/web` and served through Wails' bundled asset server. After changing Go service methods, refresh the generated JS bindings with:

```bash
wails3 generate bindings -b -d frontend/web/bindings -clean=false
```

## Building

To build a redistributable, production mode package, use:

```bash
wails3 build
```

## Packaging as an Installer

The project uses NSIS to create a Windows installer.

### Prerequisites

- [Wails v3 CLI](https://v3.wails.io/docs/getting-started/installation/) (`wails3`)
- [NSIS](https://nsis.sourceforge.io/Download) (`makensis` must be available in PATH)

### Build the installer

Run the packaging task from the project directory:

```bash
wails3 task windows:package
```

By default this builds a machine-wide (admin) installer for `amd64`.

### Output

The installer is written to:

```
bin/FluentInstall-<version>-<arch>-installer.exe
```

For example:

```
bin/FluentInstall-3.0.4-amd64-installer.exe
```

Installer metadata (name, version, copyright) is read from `build/config.yml`.

## License

This project is licensed under the [GNU General Public License v3.0 (GPL-3.0)](./LICENSE).

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for more details.
