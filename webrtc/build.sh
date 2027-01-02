#!/bin/zsh
# Builds WebRTC with the changes in patches/ and player/, and puts it in vendor/.
# usage: webrtc/build.sh <webrtc checkout>/src [stock] [known] [player] [sotto] [ios] [android]
#   For the bench, on macOS. stock: WebRTC as it comes. known: plus lower values in its jitter buffer and Opus's
#   low-delay mode. player: plus our own player. sotto: plus blocks of 2.5 ms.
#   For apps. ios: the same as sotto, for iPhones and the simulator. android: the same as player, for phones and for the
#   emulator on Apple silicon. Its blocks stay 10 ms: the microphone of WebRTC's Java sound device gives nothing shorter.
#   WebRTC builds for Android on Linux only.
# Without a name it builds the four for the bench. How to get the checkout: webrtc/README.md
set -e
version=0.1.2
here=${0:A:h}
src=${1:A}; shift
base=05e02da9d17f5844e84800fa524dd1eb57d7014c
typeset -A count=(stock 1 known 3 player 4 sotto 5 ios 5 android 4)
export DEPOT_TOOLS_METRICS=0
for name; do [ -n "$count[$name]" ] || { echo "no such build: $name"; exit 1; }; done
cd $src
[ -z "$(git status --porcelain --untracked-files=no)" ] || { echo "$src has changes of its own, they would be lost"; exit 1; }
[ $# = 0 ] && set -- stock known player sotto

build() {  # <folder in out/> <gn arguments> <target>...
  buildtools/mac/gn gen -q out/$1 --args="$2 target_cpu=\"arm64\" is_debug=false is_component_build=false symbol_level=0
    rtc_include_tests=false rtc_libvpx_build_vp9=false rtc_enable_objc_symbol_export=true
    treat_warnings_as_errors=false use_siso=false"
  nice third_party/ninja/ninja -C out/$1 -j ${JOBS:-6} ${@:3} > out/$1/build.log 2>&1 ||
    { grep -E "error:|^FAILED" -A 6 out/$1/build.log | head -60; exit 1; }
}

for name; do
  git checkout -q --detach $base
  for i in {1..$count[$name]}; do
    git apply --index $here/patches/$i-*.patch
  done
  git -c user.name=sotto -c user.email=sotto@localhost commit -qm "sotto: $name"
  mkdir -p sotto && cp $here/player/* sotto/
  to=$here/../vendor/$name
  if [ $name = android ]; then
    [ $OSTYPE = linux-gnu ] || { echo "WebRTC builds for Android on Linux only"; exit 1; }
    rm -rf $to && mkdir -p $to out/android
    # WebRTC's own script: it builds the library and puts it into an .aar, with LICENSE.md beside it
    python3 tools_webrtc/android/build_aar.py --build-dir out/android --output $to/libwebrtc.aar --arch arm64-v8a \
      --extra-gn-args symbol_level=0 rtc_libvpx_build_vp9=false treat_warnings_as_errors=false > out/android/build.log 2>&1 ||
      { grep -E "error:|^FAILED" -A 6 out/android/build.log | head -60; tail -40 out/android/build.log; exit 1; }
    unzip -l $to/libwebrtc.aar jni/arm64-v8a/libjingle_peerconnection_so.so classes.jar
    # A word of player.cc. Without patch 4 the library would have WebRTC's jitter buffer and not this
    unzip -p $to/libwebrtc.aar jni/arm64-v8a/libjingle_peerconnection_so.so | grep -a -q late_cost ||
      { echo "our player is not in the library"; exit 1; }
    echo "built vendor/android"
    continue
  fi
  if [ $name = ios ]; then
    # Xcode's linker: the one in the checkout cannot read the iPhone SDK of Xcode 27 ("unknown architecture", arm64e.x1)
    ios='target_os="ios" ios_enable_code_signing=false enable_stripping=false use_lld=false'
    build ios-arm64 "$ios target_environment=\"device\"" framework_objc
    build ios-arm64-simulator "$ios target_environment=\"simulator\"" framework_objc
    rm -rf $to && mkdir -p $to
    xcodebuild -create-xcframework -output $to/WebRTC.xcframework \
      -framework $src/out/ios-arm64/WebRTC.framework -framework $src/out/ios-arm64-simulator/WebRTC.framework
    # The licences of WebRTC and of all that is built into it. They have to go wherever the library goes.
    python3 tools_webrtc/libs/generate_licenses.py --target //sdk:framework_objc $to/WebRTC.xcframework \
      out/ios-arm64 out/ios-arm64-simulator
    for slice in $to/WebRTC.xcframework/*/WebRTC.framework; do
      xcrun strip -x -S $slice/WebRTC  # not enable_stripping: that llvm-strip can misalign the string table, and Xcode's linker refuses it
      plutil -replace CFBundleShortVersionString -string $version $slice/Info.plist
      codesign -f -s - $slice
      sdk=iphoneos target=arm64-apple-ios14.0
      [[ ${slice:h:t} = *-simulator ]] && sdk=iphonesimulator target+=-simulator
      echo '@import WebRTC; int main() { return !RTCInitializeSSL(); }' |
        xcrun --sdk $sdk clang -target $target -fmodules -fobjc-arc -x objective-c - -F ${slice:h} -framework WebRTC -o /dev/null ||
        { echo "an app cannot link ${slice:h:t}"; exit 1; }
      echo "an app links ${slice:h:t}"
    done
    echo "built vendor/ios"
    continue
  fi
  targets=(mac_framework_objc)
  [ $count[$name] -ge 4 ] && targets+=(sotto:sim)
  build sotto 'target_os="mac"' $targets
  rm -rf $to && mkdir -p $to
  cp -R out/sotto/WebRTC.framework $to/
  cp out/sotto/gen/sdk/WebRTC.framework/Headers/*.h $to/WebRTC.framework/Versions/A/Headers/ # the build leaves them out
  rm -rf $to/WebRTC.framework/Versions/A/Versions
  codesign -f -s - $to/WebRTC.framework
  if [ $count[$name] -ge 4 ]; then mkdir -p $here/../bench/bin && cp out/sotto/sim $here/../bench/bin/; fi
  echo "built vendor/$name"
done
