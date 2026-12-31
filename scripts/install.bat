@echo off
setlocal EnableExtensions
cd /d "%~dp0.."
title HeroContainer Installer

echo.
echo   HeroContainer installer
echo   -------------------------------
where go >nul 2>&1
if errorlevel 1 goto :nogo

set "ARCH=amd64"
if /i "%PROCESSOR_ARCHITECTURE%"=="ARM64" set "ARCH=arm64"
if /i "%PROCESSOR_ARCHITEW6432%"=="ARM64" set "ARCH=arm64"

echo   [*] building, the first build downloads modules and can take a minute...
powershell -NoProfile -ExecutionPolicy Bypass -File "scripts\build.ps1" -Arch %ARCH%
if errorlevel 1 goto :fail

echo   [*] installing...
start "" /wait "dist\HeroContainer-Setup.exe" /S
if errorlevel 1 goto :fail
echo   [+] installed in %LOCALAPPDATA%\Programs\HeroContainer
start "" "%LOCALAPPDATA%\Programs\HeroContainer\HeroContainerApp.exe"
call :maybepause
exit /b 0

:nogo
echo   [x] Go not found. Install it from https://go.dev/dl/ and run this again.
:fail
echo.
echo   [x] install failed.
call :maybepause
exit /b 1

:maybepause
rem only wait for a key when the window was opened by double-click
if defined HEROCONTAINER_NOPAUSE exit /b 0
echo %cmdcmdline% | find /i "%~nx0" >nul && pause
exit /b 0
