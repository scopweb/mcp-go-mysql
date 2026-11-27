@echo off
rem Compila el servidor MCP MySQL a dist\mysql-mcp-<version>.exe
rem y actualiza el alias dist\mysql-mcp.exe con la misma build.
rem
rem   build.bat              vet + tests + build (por defecto)
rem   build.bat --skip-tests build sin vet ni tests
rem   build.bat --help       esta ayuda
setlocal EnableExtensions EnableDelayedExpansion

cd /d "%~dp0"

set "SKIP_TESTS=0"

:parseArgs
if "%~1"=="" goto afterArgs
if /i "%~1"=="--skip-tests" (
    set "SKIP_TESTS=1"
) else if /i "%~1"=="--help" (
    goto usage
) else if /i "%~1"=="-h" (
    goto usage
) else (
    echo [ERROR] Opcion desconocida: %~1
    goto usage
)
shift
goto parseArgs

:afterArgs
where go >nul 2>nul
if errorlevel 1 (
    echo [ERROR] "go" no esta en el PATH. Instala Go 1.27.2 o superior.
    exit /b 1
)

rem --- version desde cmd\version.go ---
rem Se busca la linea de la constante "Version = "..."; otras lineas del
rem fichero (p.ej. "var LatestProtocolVersion = ...") tambien contienen
rem "Version" y hay que descartarlas.
set "LINE="
for /f "tokens=*" %%l in ('findstr /i /c:"Version" "cmd\version.go"') do (
    set "CAND=%%l"
    echo !CAND! | findstr /r /b /c:"Version[ ]*=" >nul 2>nul && set "LINE=!CAND!"
)
if not defined LINE (
    echo [ERROR] No se encontro la constante Version en cmd\version.go
    exit /b 1
)

set "RAW="
for /f "tokens=2 delims==" %%v in ("!LINE!") do set "RAW=%%v"
set "RAW=%RAW:"=%"
set "VERSION=%RAW: =%"

if not defined VERSION (
    echo [ERROR] Version vacia en cmd\version.go
    exit /b 1
)
echo version detectada: !VERSION!

if "!SKIP_TESTS!"=="0" goto doTests
goto doBuild

:doTests
echo.
echo [1/3] go vet ./...
call go vet ./...
if errorlevel 1 goto fail
echo [2/3] go test ./...
call go test ./...
if errorlevel 1 goto fail
goto doBuild

:doBuild
echo.
echo [3/3] go build -o dist\mysql-mcp-!VERSION!.exe ./cmd
if not exist "dist" mkdir "dist"
call go build -o "dist\mysql-mcp-!VERSION!.exe" ./cmd
if errorlevel 1 goto fail

copy /y "dist\mysql-mcp-!VERSION!.exe" "dist\mysql-mcp.exe" >nul
if errorlevel 1 goto fail

echo.
echo [OK] dist\mysql-mcp-!VERSION!.exe
echo [OK] dist\mysql-mcp.exe  (alias actualizado)
exit /b 0

:fail
echo.
echo [ERROR] La compilacion ha fallado.
exit /b 1

:usage
echo.
echo Uso: build.bat [--skip-tests]
echo.
echo   --skip-tests  no ejecuta go vet ni go test
echo   --help        muestra esta ayuda
echo.
echo Salida: "dist\mysql-mcp-<version>.exe" y "dist\mysql-mcp.exe"
echo La version se lee de cmd\version.go.
echo.
exit /b 0
