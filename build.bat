@echo off
setlocal
cd /d "%~dp0"
set CGO_ENABLED=0
set "GO=C:\Users\Administrator\sdk\go1.27.0\go\bin\go.exe"
if not exist "%GO%" (
  set "GO="
  for /f "delims=" %%i in ('where go 2^>nul') do if not defined GO set "GO=%%i"
)
if not defined GO (
  echo Go 1.27+ not found; please add go.exe to PATH.
  exit /b 1
)
"%GO%" build -ldflags="-s -w -H windowsgui" -o gobrowser.exe .
if errorlevel 1 exit /b 1
echo OK: gobrowser.exe built (GUI subsystem, no console window, symbols stripped).
endlocal
