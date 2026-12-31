@echo off
rem Builds HeroContainer and installs it. Double-click works too.
title HeroContainer Installer
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0install.ps1"
if errorlevel 1 goto :fail
call :maybepause
exit /b 0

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
