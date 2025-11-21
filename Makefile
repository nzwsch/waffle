.PHONY: default fmt

default:
	go run .

fmt:
	go fmt ./...
