@echo off

taskkill /F /IM xmover.exe >nul 2>&1
taskkill /F /IM relay.exe >nul 2>&1

if exist output (
    del /Q output\* >nul 2>&1
)
if not exist output mkdir output

echo Building xmover (Windows, GUI mode)...
set PATH=%PATH%;%GOPATH%\bin
go-winres make --in cmd\xmover\winres\winres.json --out cmd\xmover\rsrc
go build -ldflags "-H windowsgui" -o output\xmover.exe ./cmd/xmover
echo Building relay (Windows, GUI mode)...
go-winres make --in cmd\relay\winres\winres.json --out cmd\relay\rsrc
go build -ldflags "-H windowsgui" -o output\relay.exe ./cmd/relay

echo Building relay (Linux amd64)...
set GOOS=linux
set GOARCH=amd64
go build -o output\relay-linux ./cmd/relay
set GOOS=
set GOARCH=

echo Done. Output in output\
