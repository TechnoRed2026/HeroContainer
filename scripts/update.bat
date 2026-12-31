@echo off
rem Gets the newest code, builds it and installs it. Double-click works too.
rem One block, so git may replace this file while it runs.
title HeroContainer Updater
(
  git -C "%~dp0.." pull --ff-only && call "%~dp0install.bat" || (
    echo.
    echo   [x] update failed.
    if not defined HEROCONTAINER_NOPAUSE echo %cmdcmdline% | find /i "%~nx0" >nul && pause
    exit /b 1
  )
  if not defined HEROCONTAINER_NOPAUSE echo %cmdcmdline% | find /i "%~nx0" >nul && pause
  exit /b 0
)
