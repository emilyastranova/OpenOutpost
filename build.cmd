@echo off
rem Builds OpenOutpost. Needs only Go. See build.sh for what can follow it.
setlocal
cd /d "%~dp0"
set GOFLAGS=-mod=vendor
set GOTOOLCHAIN=local
set GOPROXY=off
go run ./tools/build %*
