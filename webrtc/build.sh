#!/bin/zsh
# Builds WebRTC for macOS with the changes in patches/ and player/, and puts it in vendor/ for the bench.
# usage: webrtc/build.sh <webrtc checkout>/src [stock] [known] [player] [sotto]
#   stock: WebRTC as it comes. known: plus lower values in its jitter buffer and Opus's low-delay mode.
#   player: plus our own player. sotto: plus blocks of 2.5 ms.
# Without a name it builds all four. How to get the checkout: webrtc/README.md
set -e
here=${0:A:h}
src=${1:A}; shift
base=05e02da9d17f5844e84800fa524dd1eb57d7014c
typeset -A count=(stock 1 known 3 player 4 sotto 5)
export DEPOT_TOOLS_METRICS=0
for name; do [ -n "$count[$name]" ] || { echo "no such build: $name"; exit 1; }; done
cd $src
[ -z "$(git status --porcelain --untracked-files=no)" ] || { echo "$src has changes of its own, they would be lost"; exit 1; }
[ $# = 0 ] && set -- stock known player sotto
for name; do
  git checkout -q --detach $base
  for i in {1..$count[$name]}; do
    git apply --index $here/patches/$i-*.patch
  done
  git -c user.name=sotto -c user.email=sotto@localhost commit -qm "sotto: $name"
  mkdir -p sotto && cp $here/player/* sotto/
  buildtools/mac/gn gen -q out/sotto --args='target_os="mac" target_cpu="arm64" is_debug=false is_component_build=false
    symbol_level=0 rtc_include_tests=false rtc_libvpx_build_vp9=false rtc_enable_objc_symbol_export=true
    treat_warnings_as_errors=false use_siso=false'
  targets=(mac_framework_objc)
  [ $count[$name] -ge 4 ] && targets+=(sotto:sim)
  nice third_party/ninja/ninja -C out/sotto -j ${JOBS:-6} $targets > out/sotto/build.log 2>&1 ||
    { grep -E "error|FAILED" -A 6 out/sotto/build.log | head -60; exit 1; }
  to=$here/../vendor/$name
  rm -rf $to && mkdir -p $to
  cp -R out/sotto/WebRTC.framework $to/
  cp out/sotto/gen/sdk/WebRTC.framework/Headers/*.h $to/WebRTC.framework/Versions/A/Headers/ # the build leaves them out
  rm -rf $to/WebRTC.framework/Versions/A/Versions
  codesign -f -s - $to/WebRTC.framework
  echo "built vendor/$name"
done
if [ -f out/sotto/sim ]; then mkdir -p $here/../bin && cp out/sotto/sim $here/../bin/; fi
