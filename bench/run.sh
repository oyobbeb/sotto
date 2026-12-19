#!/bin/zsh
# usage: ./run.sh ruler | quick | codec | settings | player | events | networks | loss | processing | floor | turn | full
#        ./run.sh connect | endings | revokes | restart
#        ./run.sh line <server near Seoul> <server near Tokyo>
set -e
cd ${0:A:h}
[ "$1" = line ] && exec python3 line.py "${@:2}"
mkdir -p bin results
xcrun clang -O2 -Wall -dynamiclib shim.c -install_name @rpath/libshim.dylib -o bin/libshim.dylib
xcrun clang -O2 -fobjc-arc -Wall -F ../vendor/stock -framework Foundation -framework AudioToolbox -framework WebRTC \
  -Wl,-needed_library,bin/libshim.dylib -Wl,-rpath,$PWD/bin -Wl,-rpath,${PWD:h}/vendor/stock main.m -o bin/bench
go build -o bin/lab ./lab
[ -f signal/speech.s16 ] || signal/make.sh
case "$1" in
  "") ;;
  codec|floor) bin/lab $1 | tee results/$1.md ;;
  full) for step in ruler codec floor quick processing player events networks loss settings; do ./run.sh $step; done ;;
  *) bin/lab "$1" ;;
esac
