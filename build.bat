@echo off
powershell -ExecutionPolicy Bypass -File scripts\build-windows.ps1 -SkipDeps
pause