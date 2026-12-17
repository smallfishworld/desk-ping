@echo off
setlocal
pushd "%~dp0" || exit /b 1
if not exist "%CD%\runtime\node.exe" (
  echo Packaged Node runtime is missing. Re-extract the original archive. 1>&2
  popd
  exit /b 1
)
"%CD%\runtime\node.exe" "%CD%\dist\src\index.js"
set "EXIT_CODE=%ERRORLEVEL%"
popd
exit /b %EXIT_CODE%
