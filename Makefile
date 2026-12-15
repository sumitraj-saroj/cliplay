BINARY := cliplay

.PHONY: build test vet check install install-desktop clean

build:
	go build -buildvcs=false -trimpath -o $(BINARY) .

test:
	go test -race ./...

vet:
	go vet ./...

check: vet test

install: build
	mkdir -p ~/.local/bin
	cp $(BINARY) ~/.local/bin/$(BINARY)

install-desktop: install
	~/.local/bin/$(BINARY) install-desktop

clean:
	rm -f $(BINARY)
