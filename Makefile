BINARY_NAME=magi_system

.PHONY: run build clean

run:
	go run main.go

build:
	go build -o $(BINARY_NAME) .

clean:
	rm -f $(BINARY_NAME)
