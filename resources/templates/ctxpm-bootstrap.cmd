@echo off
REM ctxpm-managed-bootstrap-wrapper
setlocal

set "SCRIPT_DIR=%~dp0"
if "%SCRIPT_DIR:~-1%"=="\" set "SCRIPT_DIR=%SCRIPT_DIR:~0,-1%"
for %%I in ("%SCRIPT_DIR%\..") do set "PROJECT_ROOT=%%~fI"

set "CLI_DIR=%PROJECT_ROOT%\.ctxpm\dependencies\skills\ctxpm\cli"
set "LOCAL_CLI=%CLI_DIR%\ctxpm.exe"

REM Fast path 1: project-local CLI binary
if exist "%LOCAL_CLI%" (
  "%LOCAL_CLI%" %*
  exit /b %ERRORLEVEL%
)

REM Fast path 2: global ctxpm on PATH (skipping this wrapper itself)
if not "%CTXPM_WRAPPER_IGNORE_GLOBAL%"=="1" (
  for /f "delims=" %%I in ('where ctxpm.exe 2^>nul') do (
    set "CAND_DIR=%%~dpI"
    call :check_global "%%I"
    if defined FOUND_GLOBAL (
      "%FOUND_GLOBAL%" %*
      exit /b %ERRORLEVEL%
    )
  )
)

REM Bootstrap path: silent checksum-verified download via PowerShell
set "CTXPM_PROJECT_ROOT=%PROJECT_ROOT%"
set "CTXPM_CLI_DIR=%CLI_DIR%"
set "CTXPM_LOCAL_CLI=%LOCAL_CLI%"
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
  "$ErrorActionPreference = 'Stop'; " ^
  "function Strip-YamlVal([string]$v) { " ^
  "  $v = $v.Trim(); if ($v -eq '') { return '' }; " ^
  "  $q = $v.Substring(0,1); " ^
  "  if ($q -eq '\"' -or $q -eq [char]39) { " ^
  "    $rest = $v.Substring(1); $idx = $rest.IndexOf($q); " ^
  "    if ($idx -ge 0) { return $rest.Substring(0,$idx) }; return $rest; " ^
  "  }; " ^
  "  if ($v.StartsWith('#')) { return '' }; " ^
  "  return ($v -replace '\s+#.*$','').Trim(); " ^
  "}; " ^
  "function Get-CtxpmVersion([string]$path) { " ^
  "  if (-not (Test-Path -LiteralPath $path)) { return 'latest' }; " ^
  "  $inDeps = $false; $itemIndent = -1; $fieldIndent = -1; $itemName = ''; $itemVer = ''; $found = $false; $result = ''; " ^
  "  foreach ($rawLine in [System.IO.File]::ReadAllLines($path)) { " ^
  "    if ($found) { break }; " ^
  "    $line = $rawLine -replace '\r$',''; " ^
  "    if ($line -match '^\s*$' -or $line -match '^\s*#') { continue }; " ^
  "    $indent = ([regex]::Match($line, '^\s*')).Length; " ^
  "    if ($indent -eq 0 -and -not $line.StartsWith('-')) { " ^
  "      if ($inDeps -and $itemName -eq 'ctxpm') { $result = $itemVer; $found = $true; break }; " ^
  "      $itemName = ''; $itemVer = ''; $itemIndent = -1; $fieldIndent = -1; " ^
  "      $inDeps = ($line -match '^dependencies:\s*(#.*)?$'); continue; " ^
  "    }; " ^
  "    if (-not $inDeps) { continue }; " ^
  "    if ($line -match '^(\s*-\s*)') { " ^
  "      if ($itemName -eq 'ctxpm') { $result = $itemVer; $found = $true; break }; " ^
  "      $itemName = ''; $itemVer = ''; $fieldIndent = -1; " ^
  "      $prefix = $Matches[1]; $itemIndent = $line.IndexOf('-'); " ^
  "      $rest = $line.Substring($prefix.Length); " ^
  "      if ($rest -ne '' -and -not $rest.StartsWith('#') -and $rest -match '^([A-Za-z_][A-Za-z0-9_-]*):(.*)$') { " ^
  "        $fieldIndent = $prefix.Length; " ^
  "        $k = $Matches[1]; $v = Strip-YamlVal $Matches[2]; " ^
  "        if ($k -eq 'name') { $itemName = $v } elseif ($k -eq 'version') { $itemVer = $v }; " ^
  "      }; continue; " ^
  "    }; " ^
  "    if ($itemIndent -ge 0 -and $indent -gt $itemIndent) { " ^
  "      $trimmed = $line.Substring($indent); " ^
  "      if ($fieldIndent -lt 0 -and $trimmed -match '^[A-Za-z_][A-Za-z0-9_-]*:') { $fieldIndent = $indent }; " ^
  "      if ($indent -eq $fieldIndent -and $trimmed -match '^([A-Za-z_][A-Za-z0-9_-]*):(.*)$') { " ^
  "        $k = $Matches[1]; $v = Strip-YamlVal $Matches[2]; " ^
  "        if ($k -eq 'name') { $itemName = $v } elseif ($k -eq 'version') { $itemVer = $v }; " ^
  "      }; " ^
  "    }; " ^
  "  }; " ^
  "  if (-not $found -and $inDeps -and $itemName -eq 'ctxpm') { $result = $itemVer; $found = $true }; " ^
  "  if (-not $found -or $result -eq '' -or $result -eq 'latest') { return 'latest' }; " ^
  "  if ($result -match '^v?[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.+-]+)?$') { " ^
  "    if ($result.StartsWith('v')) { return $result } else { return 'v' + $result }; " ^
  "  }; " ^
  "  return 'latest'; " ^
  "}; " ^
  "$owner = if ($env:CTXPM_INSTALL_OWNER) { $env:CTXPM_INSTALL_OWNER } else { 'gBearBest' }; " ^
  "$repo = if ($env:CTXPM_INSTALL_REPO) { $env:CTXPM_INSTALL_REPO } else { 'Bear.CTXPM' }; " ^
  "$reqVer = Get-CtxpmVersion (Join-Path $env:CTXPM_PROJECT_ROOT 'ctxpm.yaml'); " ^
  "$tag = $reqVer; " ^
  "if ($tag -eq 'latest') { " ^
  "  if ($env:CTXPM_INSTALL_LATEST_TAG) { $tag = $env:CTXPM_INSTALL_LATEST_TAG } " ^
  "  else { " ^
  "    $headers = @{ Accept = 'application/vnd.github+json' }; " ^
  "    $tok = if ($env:GITHUB_TOKEN) { $env:GITHUB_TOKEN } elseif ($env:GH_TOKEN) { $env:GH_TOKEN } else { '' }; " ^
  "    if ($tok) { $headers.Authorization = 'Bearer ' + $tok }; " ^
  "    try { " ^
  "      $rel = Invoke-RestMethod -Uri ('https://api.github.com/repos/' + $owner + '/' + $repo + '/releases/latest') -Headers $headers -TimeoutSec 30; " ^
  "      $tag = [string]$rel.tag_name; " ^
  "    } catch { " ^
  "      $resp = Invoke-WebRequest -Uri ('https://github.com/' + $owner + '/' + $repo + '/releases/latest') -Method Head -MaximumRedirection 5 -UseBasicParsing -TimeoutSec 30; " ^
  "      $eff = $resp.BaseResponse.ResponseUri.AbsoluteUri; " ^
  "      if ($eff -match '/releases/tag/([^?#]+)') { $tag = $Matches[1] }; " ^
  "    }; " ^
  "  }; " ^
  "}; " ^
  "if (-not $tag) { throw ('ctxpm: failed to resolve release version (requested: ' + $reqVer + ')') }; " ^
  "$rawArch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }; " ^
  "$arch = switch ($rawArch.ToUpperInvariant()) { 'AMD64' { 'amd64' } 'X86_64' { 'amd64' } 'ARM64' { 'arm64' } default { throw ('ctxpm: unsupported architecture: ' + $rawArch) } }; " ^
  "$assetVer = $tag.TrimStart('v'); " ^
  "$asset = 'ctxpm_' + $assetVer + '_windows_' + $arch + '.zip'; " ^
  "$baseUrl = if ($env:CTXPM_INSTALL_BASE_URL) { $env:CTXPM_INSTALL_BASE_URL } else { 'https://github.com/' + $owner + '/' + $repo + '/releases/download/' + $tag }; " ^
  "$workDir = Join-Path ([System.IO.Path]::GetTempPath()) ('ctxpm-bootstrap-' + [System.Guid]::NewGuid().ToString('N')); " ^
  "try { " ^
  "  New-Item -ItemType Directory -Path (Join-Path $workDir 'extract') -Force | Out-Null; " ^
  "  New-Item -ItemType Directory -Path $env:CTXPM_CLI_DIR -Force | Out-Null; " ^
  "  [Console]::Error.WriteLine('ctxpm: bootstrapping ' + $tag + ' (windows/' + $arch + ') into ' + $env:CTXPM_CLI_DIR + '...'); " ^
  "  $zipPath = Join-Path $workDir $asset; " ^
  "  $sumPath = Join-Path $workDir 'checksums.txt'; " ^
  "  Invoke-WebRequest -Uri ($baseUrl + '/' + $asset) -OutFile $zipPath -UseBasicParsing; " ^
  "  Invoke-WebRequest -Uri ($baseUrl + '/checksums.txt') -OutFile $sumPath -UseBasicParsing; " ^
  "  $expected = ''; " ^
  "  foreach ($line in [System.IO.File]::ReadAllLines($sumPath)) { " ^
  "    $parts = $line.Trim() -split '\s+'; " ^
  "    if ($parts.Length -ge 2 -and ($parts[1] -eq $asset -or $parts[1] -eq ('*' + $asset))) { $expected = $parts[0].ToLowerInvariant(); break }; " ^
  "  }; " ^
  "  if (-not $expected) { throw ('ctxpm: could not find checksum entry for ' + $asset) }; " ^
  "  $actual = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant(); " ^
  "  if ($actual -ne $expected) { throw ('ctxpm: checksum mismatch for ' + $asset + ' (expected ' + $expected + ', actual ' + $actual + ')') }; " ^
  "  $extractDir = Join-Path $workDir 'extract'; " ^
  "  Expand-Archive -LiteralPath $zipPath -DestinationPath $extractDir -Force; " ^
  "  $extractedExe = Join-Path $extractDir 'ctxpm.exe'; " ^
  "  if (-not (Test-Path -LiteralPath $extractedExe)) { throw 'ctxpm: archive did not contain expected binary: ctxpm.exe' }; " ^
  "  $tmpExe = $env:CTXPM_LOCAL_CLI + '.tmp.' + $PID; " ^
  "  $tmpCmd = (Join-Path $env:CTXPM_CLI_DIR 'ctxpm.cmd') + '.tmp.' + $PID; " ^
  "  $tmpSh = (Join-Path $env:CTXPM_CLI_DIR 'ctxpm') + '.tmp.' + $PID; " ^
  "  Copy-Item -LiteralPath $extractedExe -Destination $tmpExe -Force; " ^
  "  [System.IO.File]::WriteAllText($tmpSh, \"#!/bin/sh`nSCRIPT_DIR=`$(CDPATH= cd -- \"`$(dirname -- \"`$0\")\" && pwd)`nexec \"`${SCRIPT_DIR}/ctxpm.exe\" \"`$@\"`n\"); " ^
  "  [System.IO.File]::WriteAllText($tmpCmd, \"@echo off`r`n`\"%~dp0ctxpm.exe`\" %*`r`n\"); " ^
  "  Move-Item -LiteralPath $tmpExe -Destination $env:CTXPM_LOCAL_CLI -Force; " ^
  "  Move-Item -LiteralPath $tmpCmd -Destination (Join-Path $env:CTXPM_CLI_DIR 'ctxpm.cmd') -Force; " ^
  "  Move-Item -LiteralPath $tmpSh -Destination (Join-Path $env:CTXPM_CLI_DIR 'ctxpm') -Force; " ^
  "} finally { " ^
  "  if (Test-Path -LiteralPath $workDir) { Remove-Item -LiteralPath $workDir -Recurse -Force -ErrorAction SilentlyContinue }; " ^
  "}"
if errorlevel 1 exit /b %ERRORLEVEL%

"%LOCAL_CLI%" %*
exit /b %ERRORLEVEL%

:check_global
if "%CAND_DIR:~-1%"=="\" set "CAND_DIR=%CAND_DIR:~0,-1%"
if /I "%CAND_DIR%"=="%SCRIPT_DIR%" exit /b 0
set "FOUND_GLOBAL=%~1"
exit /b 0
