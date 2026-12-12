# FluentInstall

## About

FluentInstall is a modern Steam game management tool with a Fluent Design inspired interface.

You can configure the project by editing `build/config.yml`. More information about the project settings can be found here: https://wails.io/docs/reference/project-config

## Live Development

To run in live development mode, run `wails3 dev -config ./build/config.yml` in the project directory. This will run a Vite development server that will provide very fast hot reload of your frontend changes.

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

Run the provided PowerShell script from the `fluentinstallwails` directory:

```powershell
.\scripts\build-installer.ps1
```

By default this builds a machine-wide (admin) installer for `amd64`. You can change the scope and architecture:

```powershell
.\scripts\build-installer.ps1 -InstallScope user -Arch amd64
```

Or use the npm script from the `frontend` directory:

```bash
cd frontend
npm run build:installer
```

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
