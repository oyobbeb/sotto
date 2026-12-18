#!/bin/zsh
# usage: ./run.sh ruler | quick | codec | settings | source | networks | loss | processing | floor | full
set -e
cd ${0:A:h}
mkdir -p bin results
xcrun clang -O2 -Wall -dynamiclib bench/shim.c -install_name @rpath/libshim.dylib -o bin/libshim.dylib
xcrun clang -O2 -fobjc-arc -Wall -F vendor -framework Foundation -framework AudioToolbox -framework LiveKitWebRTC \
  -Wl,-needed_library,bin/libshim.dylib -Wl,-rpath,$PWD/bin -Wl,-rpath,$PWD/vendor bench/main.m -o bin/bench
go build -o bin/lab ./lab
[ -f signal/speech.s16 ] || signal/make.sh
case "$1" in
  "") ;;
  codec|floor) bin/lab $1 | tee results/$1.md ;;
  full) for step in ruler codec floor quick processing source networks loss settings; do $0 $step; done ;;
  *) bin/lab "$1" ;;
esac
