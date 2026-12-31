@echo off
rem HeroContainer updates itself. This does it right now, without questions.
rem One block, because older copies of this file replaced it while it ran.
(
  call "%~dp0install.bat" -Silent
  exit /b
)
