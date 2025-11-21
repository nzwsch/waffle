ARCH = amd64
APP  = waffle

.PHONY: default fmt

build:
	GOOS=linux GOARCH=$(ARCH) go build -o $(APP)

default:
	go run .

fmt:
	go fmt ./...
