#!/bin/sh
# Tries the image cli-dev as docs/container.md says: it makes, signs and runs a plugin.
#
# Usage: image-dev.sh IMAGE
set -eu
image="$1" volume="ribotic-dev-test-$$"
trap 'docker volume rm "$volume" "$volume-work" >/dev/null' EXIT
docker volume create "$volume" >/dev/null
docker volume create "$volume-work" >/dev/null

docker run --rm --cap-drop ALL --security-opt no-new-privileges --network none \
  -v "$volume:/ribotic" -v "$volume-work:/work" "$image" bash -euc '
  test "$(id -u)" = 65532
  for tool in curl git jq ssh docker; do command -v "$tool"; done
  docker buildx version
  mkdir dist
  printf "%s\n" "#!/bin/sh" "echo \"hello \$1, from ribotic \$RIBOTIC_VERSION\"" > dist/ribotic-greet-linux-amd64
  echo "{\"name\": \"greet\", \"summary\": \"Greets people\"}" > plugin.json
  ribotic-plugin pack --version 0.0.1 dist
  ribotic-plugin keygen --out greet.key
  ribotic-plugin sign --key greet.key dist
  ribotic help plugin | grep -q "untrust NAME"
  if ribotic help | grep "replace ribotic"; then exit 1; fi
  if out="$(ribotic update 2>&1)"; then exit 1; fi
  echo "$out" | grep "is not supported in a container"
  ribotic plugin trust greet --key greet.key.pub
  ribotic plugin install greet --from dist
  ribotic greet World | grep -x "hello World, from ribotic $(ribotic version | cut -d" " -f2)"
'
echo "ok: a plugin was made, signed and started in $image"
if [ -S /var/run/docker.sock ]; then
  docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
    --group-add "$(stat -c %g /var/run/docker.sock)" "$image" docker version --format 'ok: Docker {{.Server.Version}} on the host'
fi
