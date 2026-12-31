# Contributing

Sotto is small and young. Fixes, questions, and measurements from your own lines and phones are all welcome.

## Before a larger change

Open an issue first and say what you want to change and why. That saves you the work if it does not fit.

## What a pull request needs

**1. Tests that pass.** From the top folder:

```sh
bench/run.sh ruler                           # 15 s. Builds the bench and proves it on delays known beforehand
(cd bench && go vet ./... && go test ./...)  # 1.5 min
xcodebuild test -scheme SottoKit -destination 'platform=iOS Simulator,name=iPhone 17 Pro'  # for changes in sdk/ios
```

They need the libraries in `vendor/`, which [`webrtc/build.sh`](webrtc/README.md) makes. Run the first line first: it also
makes the test speech.

**2. A test with every fix**, one that fails without the fix.

**3. Numbers with every claim.** A change that is meant to lower the delay, or to keep the sound as good, comes with the
table from before and from after. `bench/run.sh quick` takes 35 seconds, `bench/run.sh networks` 15 minutes. Say which
Mac and which macOS they ran on. What was not measured is said to be not measured.

**4. Plain English** in code, comments and commit messages: short sentences, everyday words, and why a thing is there
rather than what it is. Commit messages follow [Conventional Commits](https://www.conventionalcommits.org), as in
`fix(bench): ...` or `feat(sdk): ...`.

## Changes to WebRTC itself

The files in `webrtc/patches` are diffs against the commit that `webrtc/build.sh` calls `base`. Every build takes the
first few of them in the order of their numbers, so each one has to apply after those before it. Keep them small: every
line in there has to be carried to the next version of WebRTC. What can live in `webrtc/player` should live there.

## Licence

Sotto is under the [Apache License 2.0](LICENSE), and so is what you send in a pull request. Lines taken from WebRTC
keep [WebRTC's licence](webrtc/LICENSE.webrtc), see [NOTICE](NOTICE).

## How we talk

See the [code of conduct](CODE_OF_CONDUCT.md). For a security hole, see [SECURITY.md](SECURITY.md) and do not open an issue.
