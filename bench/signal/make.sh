#!/bin/zsh
# Makes signal/speech.s16, 30 s of speech to send through the calls: two Korean and two Japanese voices of macOS `say`,
# with faint noise, raw 16-bit mono at 48 kHz. The file stays out of git, because Apple licenses what its voices say
# for personal use only. Needs ffmpeg. Another macOS version may speak a little differently.
set -e
cd ${0:A:h}
t=$(mktemp -d)
trap 'rm -rf $t' EXIT
speak() { # file, voice, locale, text
  local v=$(say -v '?' | sed -nE "s/^($2.*[^ ]) +$3 +#.*/\1/p" | head -1)
  [ -n "$v" ] || { echo "no macOS voice $2 for $3: add it in System Settings" >&2; exit 1; }
  say -v "$v" -o $t/$1.wav --file-format=WAVE --data-format=LEI16@48000 "$4"
}
speak 1 Yuna ko_KR "안녕하세요, 오늘 하루는 어떻게 보내셨어요? 저는 점심에 비빔밥을 먹고 한강을 조금 걸었어요."
speak 2 Reed ko_KR "와, 좋았겠네요. 저는 하루 종일 회의가 있어서 이제야 겨우 쉬고 있어요. 혹시 일본에 가 본 적 있어요?"
speak 3 Kyoko ja_JP "こんばんは。今日は東京もとても寒かったです。週末は友達と映画を見に行く予定です。"
speak 4 Rocko ja_JP "そうなんですね。僕は来月ソウルに行くので、おいしいお店を教えてください。楽しみにしています。"
ffmpeg -v error -y -i $t/1.wav -i $t/2.wav -i $t/3.wav -i $t/4.wav -filter_complex "anoisesrc=r=48000:c=pink:a=0.002:d=120:s=7[n];[0][1][2][3]concat=n=4:v=0:a=1,loudnorm=I=-20:TP=-3,aresample=48000[s];[s][n]amix=inputs=2:duration=first:normalize=0[o]" \
  -map "[o]" -ac 1 -f s16le ${1:-speech.s16}
