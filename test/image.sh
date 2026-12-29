#!/bin/sh
# Tries the image of ribotic as docs/container.md says. It makes a plugin with a key of
# its own, in the directory WORK.
#
# Usage: image.sh IMAGE WORK, where WORK holds greet/ (a signed release) and test.key.pub
set -eu
image="$1" work="$2" volume="ribotic-test-$$"
hard="--rm --read-only --cap-drop ALL --security-opt no-new-privileges"
trap 'docker volume rm "$volume" "$volume-user" >/dev/null' EXIT
docker volume create "$volume" >/dev/null
docker volume create "$volume-user" >/dev/null

# expect CODE TEXT ARGUMENTS...: runs docker with the arguments
expect() {
  code="$1" text="$2" got=0
  shift 2
  # shellcheck disable=SC2086 # the options are words
  out="$(docker run $hard "$@" 2>&1)" || got=$?
  case "$got $out" in
    "$code "*"$text"*) echo "ok: $text" ;;
    *) echo "FAILED, code $got, want $code and '$text': $out"; exit 1 ;;
  esac
}

expect 0 "No plugins are installed" "$image" help
expect 1 "is not supported in a container" "$image" update --version 0.1.0
expect 1 "are not supported in this container image" "$image" plugin trust greet --key test.key.pub
expect 1 "are not supported in this container image" "$image" plugin untrust greet
# hidden TEXT ARGUMENTS...: the help does not show what the image does not support
hidden() {
  text="$1"
  shift
  # shellcheck disable=SC2086 # the options are words
  out="$(docker run $hard "$@")"
  case "$out" in
    *"$text"*) echo "FAILED: the help shows '$text': $out"; exit 1 ;;
    *) echo "ok: the help does not show '$text'" ;;
  esac
}
hidden "update    replace" "$image" help
hidden trust "$image" help plugin
expect 0 "untrust NAME" -e RIBOTIC_ALLOW_TRUST=1 "$image" help plugin

for user in "65532:65532 $volume" "1000:1000 $volume-user"; do
  mounts="--user ${user% *} --volume ${user#* }:/ribotic"
  # shellcheck disable=SC2086
  {
    expect 0 "may sign the plugin greet" $mounts -e RIBOTIC_ALLOW_TRUST=1 -v "$work:/work:ro" "$image" plugin trust greet --key test.key.pub
    expect 0 "greet 0.0.1 is installed" $mounts -v "$work:/work:ro" "$image" plugin install greet --from greet
    expect 0 "hello World" $mounts --network none "$image" greet say World
    expect 0 "hello again" $mounts:ro --network none "$image" greet say again
  }
done

# Somebody changes the plugin in the volume.
docker run --rm -v "$volume:/v" busybox:stable sh -c 'echo x >> /v/plugins/greet/0.0.1/ribotic-greet-linux-amd64'
expect 125 "is not the program in the signed manifest" -v "$volume:/ribotic" "$image" greet say World

if docker run --rm --entrypoint /bin/sh "$image" -c true 2>/dev/null; then
  echo "FAILED: the image has a shell"; exit 1
fi
echo "ok: no shell"
