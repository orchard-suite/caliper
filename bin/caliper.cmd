@echo off
rem Starts the program built for this machine, on Windows. bin/caliper says how.
setlocal
set "arch=amd64"
if /i "%PROCESSOR_ARCHITECTURE%"=="ARM64" set "arch=arm64"
if /i "%PROCESSOR_ARCHITEW6432%"=="ARM64" set "arch=arm64"
if not exist "%~dp0windows-%arch%\caliper.exe" (
  echo caliper: this copy of the plugin holds no program for windows-%arch%. Install a released plugin; a checkout holds none until make plugin. 1>&2
  exit /b 1
)
"%~dp0windows-%arch%\caliper.exe" %*
