@echo off
setlocal
cd /d "%~dp0"

if not exist "bin" mkdir "bin"

go build -o "bin\discord-screenshare.exe" .
if errorlevel 1 (
    echo Falha ao compilar o projeto.
    exit /b 1
)

echo Executavel gerado em: %cd%\bin\discord-screenshare.exe
endlocal
