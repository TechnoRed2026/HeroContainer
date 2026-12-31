@echo off
rem Gets the newest HeroContainer installer and opens it. Double-click works too.
title HeroContainer
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0get.ps1" %*
if not errorlevel 1 exit /b 0
echo %cmdcmdline% | find /i "%~nx0" >nul && pause
exit /b 1
