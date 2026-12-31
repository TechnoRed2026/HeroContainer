@echo off
setlocal EnableExtensions
cd /d "%~dp0.."
title HeroContainer Updater

echo.
echo   HeroContainer updater
echo   -------------------------------
set "PAUSE_AT_END="
if not defined HEROCONTAINER_NOPAUSE echo %cmdcmdline% | find /i "%~nx0" >nul && set "PAUSE_AT_END=1"
set "HEROCONTAINER_NOPAUSE=1"
ver >nul

rem git pull may rewrite this file while it runs; cmd reads a whole block first.
(
  if exist ".git" git pull --ff-only
  if not errorlevel 1 call "scripts\install.bat"
  if errorlevel 1 (
    echo.
    echo   [x] update failed.
    if defined PAUSE_AT_END pause
    exit /b 1
  )
  if defined PAUSE_AT_END pause
  exit /b 0
)
