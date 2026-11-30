$ErrorActionPreference = "Stop"

$Repo = "rddnv/wefto"
$InstallDir = if ($env:WEFTO_INSTALL_DIR) { $env:WEFTO_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\wefto" }
$Version = $env:WEFTO_VERSION

$Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
  "X64"   { "amd64" }
  "Arm64" { "arm64" }
  default { throw "Unsupported Windows architecture: $_" }
}

if (-not $Version) {
  $Response = Invoke-WebRequest -Uri "https://github.com/$Repo/releases/latest" -MaximumRedirection 5 -UseBasicParsing
  $FinalUri = if ($Response.BaseResponse.ResponseUri) { $Response.BaseResponse.ResponseUri.AbsoluteUri } else { $Response.BaseResponse.RequestMessage.RequestUri.AbsoluteUri }
  $Version = ($FinalUri -split "/")[-1]
  if (-not $Version -or $Version -eq "latest") {
    throw "Could not resolve latest release version."
  }
}

$Archive = "wefto_${Version}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Version"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("wefto-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
  $ArchivePath = Join-Path $TmpDir $Archive
  $SumsPath = Join-Path $TmpDir "SHA256SUMS.txt"

  Write-Host "Downloading Wefto $Version (windows/$Arch)..."
  Invoke-WebRequest -Uri "$BaseUrl/$Archive" -OutFile $ArchivePath -UseBasicParsing
  Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS.txt" -OutFile $SumsPath -UseBasicParsing

  $Expected = $null
  foreach ($Line in Get-Content $SumsPath) {
    $Parts = ($Line.Trim() -split "\s+")
    if ($Parts.Length -ge 2 -and $Parts[1] -eq $Archive) {
      $Expected = $Parts[0].ToLowerInvariant()
      break
    }
  }
  if (-not $Expected) {
    throw "Checksum entry for $Archive not found in SHA256SUMS.txt."
  }

  $Actual = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($Actual -ne $Expected) {
    throw "SHA-256 checksum mismatch for $Archive."
  }

  Expand-Archive -Path $ArchivePath -DestinationPath $TmpDir -Force
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  $TargetExe = Join-Path $InstallDir "wefto.exe"
  Copy-Item -Path (Join-Path $TmpDir "wefto.exe") -Destination $TargetExe -Force

  $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
  $PathEntries = if ($UserPath) { $UserPath -split ";" } else { @() }
  if ($PathEntries -notcontains $InstallDir) {
    $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    Write-Host "Added $InstallDir to your user PATH. Restart your terminal to use 'wefto'."
  }

  $InstalledVersion = & $TargetExe --version
  Write-Host "Installed $InstalledVersion to $TargetExe"
} finally {
  Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
