## What and why

## How it was checked

- [ ] `bench/run.sh ruler`
- [ ] `go vet ./... && go test ./...` in `bench`
- [ ] `xcodebuild test -scheme SottoKit ...`, for changes in `sdk/ios`
- [ ] For a change to delay or sound: the bench table from before and from after, below, with the Mac and macOS it ran on
