# Security

Sotto carries voice calls, so a hole in it matters.

## How to report one

Please do not open a public issue. Use **Security → Report a vulnerability** on this repository, or go straight to
<https://github.com/oyobbeb/sotto/security/advisories/new>. Only the maintainer sees what you write there.

Say what you found, how to see it, and which commit you looked at. You get an answer as soon as it has been read, and
credit in the fix unless you would rather not.

## What is covered

- `sdk/ios`, the patches in `webrtc/patches`, and the player in `webrtc/player`.
- Only the newest commit on `main`. There are no releases yet.

A hole in WebRTC that is also there without these patches belongs to the WebRTC project. Report it to them, and here
too, so that the next build picks up the fix.

`bench` is a measuring tool that runs calls on your own Mac. Its relay does not check who sends, as the top of
`bench/relay/relay.go` says, and is not meant to face the internet.
