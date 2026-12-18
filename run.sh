#!/bin/zsh
# usage: ./run.sh ruler | quick | codec | settings | source | networks | processing | full
set -e
cd ${0:A:h}
mkdir -p bin
xcrun clang -O2 -Wall -dynamiclib bench/qos.c -install_name @rpath/libqos.dylib -o bin/libqos.dylib
xcrun clang -O2 -fobjc-arc -Wall -F vendor -framework Foundation -framework AudioToolbox -framework LiveKitWebRTC \
  -Wl,-needed_library,bin/libqos.dylib -Wl,-rpath,$PWD/bin -Wl,-rpath,$PWD/vendor bench/main.m -o bin/bench
go build -o bin/lab ./lab
[ -f signal/speech.s16 ] || signal/make.sh
case "$1" in
  "") ;;
  full) for step in ruler codec processing source networks settings; do bin/lab $step; done ;;
  *) bin/lab "$1" ;;
esac
