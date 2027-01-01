---
title: "Testing the Windows installer"
description: >
  Verify that a minikube installer installs the expected binary and removes its system changes.
---

Use this smoke test for a release candidate or a change to the Windows installer.
It runs the actual installer and uninstaller, not just the compiler. It does not
require a Kubernetes driver or start a cluster.

## Get the installer

Use a fresh **x64 Windows** VM or Windows Sandbox with no existing minikube
installation. The installer writes to Program Files, the all-users Start Menu,
the uninstall registry, and the machine PATH. Run the PowerShell blocks in order
in the **same elevated, 64-bit PowerShell session** inside the test machine.

For a release, use the exact tag under test, **not `latest`**. Start in an empty
working directory. Replace the example tag with a published release or prerelease:

```powershell
$ErrorActionPreference = 'Stop'
$tag = 'v1.40.0-rc.0'
$url = "https://github.com/kubernetes/minikube/releases/download/$tag/minikube-installer.exe"
Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile .\minikube-installer.exe
```

For an unpublished PR, use a clean checkout of the commit under review. In a
[minikube build environment]({{< relref "/docs/contrib/building/binaries" >}})
on Linux or WSL with NSIS installed (`sudo apt-get install nsis` on Ubuntu), run
`make out/minikube-installer.exe`. Copy `out/minikube-installer.exe` to the test
directory on Windows. Set `$ErrorActionPreference` and `$tag` as above, using
the version configured in that checkout, and **skip the download**.

## Install and run the binary

Capture the machine PATH before installing. Use the installed executable's
absolute path: the current shell will not automatically pick up a new machine
PATH, and a bare `minikube` command could run a different copy.

```powershell
$dir = Join-Path $env:ProgramFiles 'Kubernetes\Minikube'
$exe = Join-Path $dir 'minikube.exe'
$shortcut = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'Kubernetes\Minikube.lnk'
# The NSIS installer registers in the 32-bit registry view on x64 Windows.
$key = 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\Kubernetes Minikube'
function Get-MachinePathEntries {
    [Environment]::GetEnvironmentVariable('Path', 'Machine') -split ';' | Where-Object { $_ }
}
$before = @(Get-MachinePathEntries)
if ((Test-Path $dir) -or (Test-Path $key) -or (Test-Path $shortcut) -or $before -contains $dir) {
    throw 'Existing installation state: use a clean test machine.'
}

$install = Start-Process .\minikube-installer.exe -ArgumentList '/S' -Wait -PassThru
if ($install.ExitCode -ne 0) { throw "Installer exited $($install.ExitCode)" }
$info = & $exe version -o json | ConvertFrom-Json
if ($LASTEXITCODE -ne 0 -or $info.minikubeVersion -cne $tag) { throw "Expected minikube $tag" }
$info | Select-Object minikubeVersion, commit
```

For a PR, compare the printed commit with `git rev-parse HEAD` from the build
checkout. Check the Windows version fields as well: for `v1.40.0-rc.0`, Apps &
Features should show `1.40.0-rc.0`, but the major and minor values should
still be the numbers `1` and `40`.

```powershell
$display = $tag.Substring(1)
$major, $minor = $display.Split('.')[0..1]
$app = Get-ItemProperty -LiteralPath $key
if ($app.DisplayVersion -cne $display -or
    $app.VersionMajor -isnot [int] -or $app.VersionMajor -ne [int]$major -or
    $app.VersionMinor -isnot [int] -or $app.VersionMinor -ne [int]$minor) {
    throw 'Incorrect uninstall registry version'
}
foreach ($file in @("$dir\uninstall.exe", "$dir\update_path.ps1", "$dir\logo.ico", $shortcut)) {
    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) { throw "Missing $file" }
}
$link = (New-Object -ComObject WScript.Shell).CreateShortcut($shortcut)
if ($link.TargetPath -ne $exe) { throw 'Start Menu shortcut points to the wrong binary' }
if (@(Get-MachinePathEntries | Where-Object { $_ -eq $dir }).Count -ne 1) { throw 'Incorrect machine PATH' }
```

## Uninstall and check cleanup

Run the installed uninstaller, not the downloaded installer. NSIS can finish
cleanup in a child process, so allow time for the files and registration to disappear.

```powershell
$uninstall = Start-Process "$dir\uninstall.exe" -ArgumentList '/S' -Wait -PassThru
if ($uninstall.ExitCode -ne 0) { throw "Uninstaller exited $($uninstall.ExitCode)" }
$deadline = (Get-Date).AddSeconds(60)
while ((Test-Path $dir) -or (Test-Path $key) -or (Test-Path $shortcut)) {
    if ((Get-Date) -ge $deadline) { throw 'Uninstall left files, a shortcut, or a registry entry' }
    Start-Sleep -Milliseconds 500
}
if (((Get-MachinePathEntries) -join ';') -cne ($before -join ';')) { throw 'Machine PATH entries changed' }
```

The PATH comparison checks entries and order, ignoring empty entries such as
a trailing semicolon. Report the Windows version, tag and commit, and whether
install, `minikube version`, and uninstall passed. `/S` tests silent mode;
to test the wizard, repeat on a fresh desktop VM without `-ArgumentList '/S'`.

## Using the smoke test for releases

A proposed GitHub Actions release gate is:

1. Publish a prerelease such as `v1.40.0-rc.0` with the installers and packages users will download.
2. On clean Windows, macOS, and Linux runners, install **that tag's published artifact**, run the installed `minikube version`, verify the tag, then uninstall and check cleanup. Use the Windows checks above for the `.exe`. If testing cluster startup too, use a runner with a supported driver and a disposable profile.
3. Create `v1.40.0` only after all platforms pass. If a check fails, fix it and test a new candidate. Repeat the smoke tests against the final artifacts: the release version and its packages differ from the candidate's.
