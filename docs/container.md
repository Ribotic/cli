# ribotic in a container

`ghcr.io/ribotic/cli` holds `ribotic` for linux/amd64 and linux/arm64, and nothing
else: no shell, no package manager, no plugins. It runs as user 65532 and is about 8 MB to
download.

    docker run --rm ghcr.io/ribotic/cli:0.2.0 version

There are two places for your files:

| Directory | What to mount there |
| --- | --- |
| `/ribotic` | a volume for the plugins, so that they are downloaded once |
| `/work` | the directory of your project; the commands start here |

## Keep the plugins in a volume

    docker volume create ribotic
    docker run --rm -v ribotic:/ribotic ghcr.io/ribotic/cli:0.2.0 plugin install hello@0.1.0
    docker run --rm -v ribotic:/ribotic ghcr.io/ribotic/cli:0.2.0 hello say World

Without the volume a plugin is gone when the container stops. The volume is only a cache:
`ribotic` checks the signature and the program at each start, so a plugin that somebody
changed in the volume does not run. A plugin that is in the volume starts without a network.

The keys that you trust with `ribotic plugin trust` are in the volume too. Let only people
and jobs that trust each other share it.

## Work on your own files

    docker run --rm -v ribotic:/ribotic -v "$PWD:/work" --user "$(id -u):$(id -g)" \
      ghcr.io/ribotic/cli:0.2.0 hello say World

On Linux `--user` gives the plugin your rights, so that it can read your files and what it
writes is yours. Use one volume per user: the plugins belong to the user that installed
them. With Docker Desktop on Windows and macOS you can leave `--user` out.

On Linux the container can also share the plugins with a `ribotic` on the computer itself:

    -v "$HOME/.local/share/ribotic:/ribotic"

This makes it feel like the program itself:

    alias ribotic='docker run --rm -it -v ribotic:/ribotic -v "$PWD:/work" --user "$(id -u):$(id -g)" ghcr.io/ribotic/cli:0.2.0'

## Lock it down

`ribotic` needs no rights and writes only in `/ribotic`:

    docker run --rm --read-only --cap-drop ALL --security-opt no-new-privileges \
      -v ribotic:/ribotic ghcr.io/ribotic/cli:0.2.0 hello say World

A plugin may need more, such as `--tmpfs /tmp`. When the plugins are installed, add
`--network none` if they need no network, and mount the volume with `:ro`.

## Plugins that need other programs

A plugin can start only what is in the image. The plugin `image` (Ribotic Image Foundry)
starts `docker`, `buildx` and `git`, so it does not run in this image; it will get an image
of its own. For your own plugins, copy `ribotic` into an image that has what they need:

    FROM debian:stable-slim
    RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git
    COPY --from=ghcr.io/ribotic/cli:0.2.0 /usr/local/bin/ribotic /usr/local/bin/

An image with a plugin in it, for a computer without a network, is two lines:

    FROM ghcr.io/ribotic/cli:0.2.0
    RUN ["ribotic", "plugin", "install", "hello@0.1.0"]

Do not mount a volume on `/ribotic` then: an older volume hides the plugins of the image.

## Update

`ribotic update` does not work in a container: take a newer image. Name a version, or the
digest, and not `latest`, in anything that must do the same tomorrow.

## Check the image

Our release workflow on GitHub makes the image from the programs of the signed release,
and signs it (SLSA build level 3). The job that signs runs no code of `ribotic`:

    gh attestation verify oci://ghcr.io/ribotic/cli:0.2.0 --repo Ribotic/cli \
      --signer-workflow Ribotic/plugin-sdk/.github/workflows/image.yml

The list of its contents (SBOM) is in the registry with the image:

    docker buildx imagetools inspect ghcr.io/ribotic/cli:0.2.0 --format '{{json .SBOM}}'
