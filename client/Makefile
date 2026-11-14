# 客户端的编译和运行（界面取 WEB_VERSION 指定版本的 web 产物包嵌进去）。

WAILS ?= $(HOME)/go/bin/wails3

.PHONY: build run

# client 要 Go 1.26（go.mod 的 toolchain go1.26.10），本机的 Go 是 1.25 时由 go 自动下载，所以不能用 GOTOOLCHAIN=local。
build:
	GOTOOLCHAIN=auto $(WAILS) task build

run: build
	./bin/Doclite
