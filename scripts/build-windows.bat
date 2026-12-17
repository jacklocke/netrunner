@echo off
rem Doppio click: compila NetRunner per Windows e apre la cartella dist.
rem Gli argomenti vengono passati allo script PowerShell, es.:
rem   build-windows.bat -Variant desktop
rem   build-windows.bat -Arch arm64 -Test
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0build-windows.ps1" %*
if errorlevel 1 pause
