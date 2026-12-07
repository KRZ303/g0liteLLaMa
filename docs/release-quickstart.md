# Run a g0liteLLaMa core release

The standalone core includes the browser UI. Open a terminal in the artifact
directory for your platform. On first run, use `setup` to create an account
and choose storage folders.

On Linux or macOS, run these commands.

```bash
./g0litellama setup
./g0litellama -launch-runtime=false
```

For the standalone Windows core artifact, use PowerShell.

```powershell
.\g0litellama.exe setup
.\g0litellama.exe -launch-runtime=false
```

Open the URL printed by the core. The default is `http://127.0.0.1:9379/`.
Sign in with the account from terminal setup. Use **Setup** in the browser
to install runtimes and models.

The native Windows desktop app is built separately with Wails.
[Desktop build and run commands](https://github.com/KRZ303/g0liteLLaMa#build) · [Headless service guide](https://github.com/KRZ303/g0liteLLaMa/blob/main/docs/headless-service.md)
