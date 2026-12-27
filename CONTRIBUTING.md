# Contributing

Bug reports and pull requests are welcome. For a new feature, please open an issue first.

Before you send a pull request:

```bash
gofmt -l .
go vet ./...
go test ./...
```

Add a test for what you change, and a line in `CHANGELOG.md`.
