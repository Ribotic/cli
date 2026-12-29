# ribotic in a container

`ghcr.io/ribotic/cli` holds `ribotic` for linux/amd64 and linux/arm64, and nothing
else: no shell, no package manager, no plugins. It runs as user 65532 and is about 8 MB to
download.

    docker run --rm ghcr.io/ribotic/cli:0.4.0 version

There are two places for your files:

| Directory | What to mount there |
| --- | --- |
| `/ribotic` | a volume for the plugins, so that they are downloaded once |
| `/work` | the directory of your project; the commands start here |

## Keep the plugins in a volume

    docker volume create ribotic
    docker run --rm -v ribotic:/ribotic ghcr.io/ribotic/cli:0.4.0 plugin install hello@0.1.0
    docker run --rm -v ribotic:/ribotic ghcr.io/ribotic/cli:0.4.0 hello say World

Without the volume a plugin is gone when the container stops. The volume is only a cache:
`ribotic` checks the signature and the program at each start, so a plugin that somebody
changed in the volume does not run. A plugin that is in the volume starts without a network.

The keys that you trust are in the volume too. Let only people and jobs that trust each other
share it.

## Plugins with a key of their own

In `cli` the commands `plugin trust` and `plugin untrust` are not supported, and the help does
not show them: a job in production should not decide by itself whom it trusts. Who starts the
container can allow them, with `RIBOTIC_ALLOW_TRUST=1`:

    docker run --rm -e RIBOTIC_ALLOW_TRUST=1 -v ribotic:/ribotic -v "${PWD}:/work:ro" \
      ghcr.io/ribotic/cli:0.4.0 plugin trust greet --key greet.key.pub

You need this once: the key is in the volume, and from then on the plugin installs and starts
without the variable. In `cli-dev`, and in `ribotic` outside a container, the commands always
work. The variable guards against mistakes, not against somebody who can write in the volume
or can start containers.

## Work on your own files

    docker run --rm -v ribotic:/ribotic -v "$PWD:/work" --user "$(id -u):$(id -g)" \
      ghcr.io/ribotic/cli:0.4.0 hello say World

On Linux `--user` gives the plugin your rights, so that it can read your files and what it
writes is yours. Use one volume per user: the plugins belong to the user that installed
them. With Docker Desktop on Windows and macOS you can leave `--user` out.

On Linux the container can also share the plugins with a `ribotic` on the computer itself:

    -v "$HOME/.local/share/ribotic:/ribotic"

This makes it feel like the program itself:

    alias ribotic='docker run --rm -it -v ribotic:/ribotic -v "$PWD:/work" --user "$(id -u):$(id -g)" ghcr.io/ribotic/cli:0.4.0'

## Lock it down

`ribotic` needs no rights and writes only in `/ribotic`:

    docker run --rm --read-only --cap-drop ALL --security-opt no-new-privileges \
      -v ribotic:/ribotic ghcr.io/ribotic/cli:0.4.0 hello say World

A plugin may need more, such as `--tmpfs /tmp`. When the plugins are installed, add
`--network none` if they need no network, and mount the volume with `:ro`.

## Plugins that need other programs

A plugin can start only what is in the image. The plugin `image` (Ribotic Image Foundry)
starts `docker`, `buildx` and `git`, so it does not run in this image; `cli-dev` below has
them. For your own plugins, copy `ribotic` into an image that has what they need:

    FROM debian:stable-slim
    RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git
    COPY --from=ghcr.io/ribotic/cli:0.4.0 /usr/local/bin/ribotic /usr/local/bin/

An image with a plugin in it, for a computer without a network, is two lines:

    FROM ghcr.io/ribotic/cli:0.4.0
    RUN ["ribotic", "plugin", "install", "hello@0.1.0"]

Do not mount a volume on `/ribotic` then: an older volume hides the plugins of the image.

`ribotic` knows our images by the variable `RIBOTIC_IMAGE`, which is `cli` or `cli-dev`. An image
that starts `FROM` one of them has it too. An image that only copies the program, as above, does
not: add `ENV RIBOTIC_IMAGE=cli` if it must behave the same. To trust a key while you build an
image `FROM` `cli`, set `RIBOTIC_ALLOW_TRUST=1` with `ARG`, so that it is not in the result.

## Develop in a container

`ghcr.io/ribotic/cli-dev` is the same `ribotic` on Alpine Linux, with a shell, `git`, `curl`,
`jq`, `ssh`, the client of Docker with `buildx`, and `ribotic-plugin` to make and sign plugins.
It is about 65 MB to download. Use it to develop and in CI, and `cli` for the rest: more
programs are more ways in.

Go to your project and open a shell, in PowerShell, bash or zsh:

    docker run --rm -it --user root -e HOME=/ribotic -v ribotic-dev:/ribotic -v "${PWD}:/work" -v /var/run/docker.sock:/var/run/docker.sock ghcr.io/ribotic/cli-dev:0.4.0

This one line gives you everything:

| Part | What it does |
| --- | --- |
| `-v "${PWD}:/work"` | your project, in the directory where the shell starts; changes are on your computer at once |
| `-v ribotic-dev:/ribotic` | a volume that keeps the plugins, so that they are downloaded once |
| `-e HOME=/ribotic` | keeps the settings in that volume too, such as the builders of `buildx` |
| `-v /var/run/docker.sock:...` | the Docker of your computer, for plugins that build images |
| `--user root` | may use Docker, and may install more with `apk add` |

**On Linux without Docker Desktop**, files that root writes in your project belong to root. Run
it as yourself instead, with a volume of its own:

    docker run --rm -it --user "$(id -u):$(id -g)" --group-add "$(stat -c %g /var/run/docker.sock)" -e HOME=/ribotic -v ribotic-me:/ribotic -v "${PWD}:/work" -v /var/run/docker.sock:/var/run/docker.sock ghcr.io/ribotic/cli-dev:0.4.0

**The Docker socket is root on your computer.** Whoever can use it can read and change
everything there. Leave out `-v /var/run/docker.sock:...` when no plugin needs Docker. After a
`docker login` in the container, the login is in the volume.

### Build images with `ribotic image`

The plugin `image` is not out yet. When it is, this is how it works in the shell of above:

    ribotic plugin install image
    ribotic image builder create path/to/spec
    ribotic image build --load --tag my-image:1 path/to/spec

You do the first two once: the volume keeps the plugin and the builder. The image that you
build is in the Docker of your computer, also after the container is gone. A plugin that starts
containers with a directory of your project must name the path on your computer, not `/work`;
`image` sends its files to Docker itself, and does not have this problem.

### In CI

The image has no entrypoint, so a CI system can start its own commands. In GitLab:

    greet:
      image: ghcr.io/ribotic/cli-dev:0.4.0
      script:
        - ribotic plugin install hello@0.2.0
        - ribotic hello say World

### In an editor

For VS Code and other editors with dev containers, put this in `.devcontainer/devcontainer.json`
of your project. It gives the same project, volume and Docker as the line above:

    {
      "image": "ghcr.io/ribotic/cli-dev:0.4.0",
      "remoteUser": "root",
      "containerEnv": { "DOCKER_CONFIG": "/ribotic/.docker" },
      "mounts": [
        "source=ribotic-dev,target=/ribotic,type=volume",
        "source=/var/run/docker.sock,target=/var/run/docker.sock,type=bind"
      ]
    }

## Update

`ribotic update` is not supported in our images, and the help does not show it: take a newer
image. Name a version, or the digest, and not `latest`, in anything that must do the same
tomorrow.

## Check the image

Our release workflow on GitHub makes the image from the programs of the signed release,
and signs it (SLSA build level 3). The job that signs runs no code of `ribotic`:

    gh attestation verify oci://ghcr.io/ribotic/cli:0.4.0 --repo Ribotic/cli \
      --signer-workflow Ribotic/plugin-sdk/.github/workflows/image.yml

The same goes for `cli-dev`. Each week we look for known vulnerabilities in both images, and
a new version brings the fixes. For the packages of Alpine we go by the list of Alpine, which
does not look at the libraries inside a program: `docker buildx` can have vulnerabilities there
until its makers bring out a new version. `cli` does not have this problem.

The list of its contents (SBOM) is in the registry with the image:

    docker buildx imagetools inspect ghcr.io/ribotic/cli:0.4.0 --format '{{json .SBOM}}'
