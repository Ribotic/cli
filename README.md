# ribotic

The command line of Ribotic. `ribotic` itself does little: it installs plugins, checks
their signatures and starts them, and it updates itself. Each function is a plugin.

    ribotic plugin install image
    ribotic image build

> This is new, and the commands can change until version 1.0.0. The plugin `image` (Ribotic
> Image Foundry, production images for ROS 2) is not out yet. `hello` is an example that
> works: `ribotic plugin install hello` and `ribotic hello say World`.

## Install

Take the program for your platform from the
[releases](https://github.com/ribotic/cli/releases), and check it before you run it the
first time. This needs the [GitHub CLI](https://cli.github.com):

    gh attestation verify ribotic-linux-amd64 --repo Ribotic/cli \
      --signer-workflow Ribotic/plugin-sdk/.github/workflows/release.yml

Then rename it to `ribotic` (`ribotic.exe` on Windows), make it executable on Linux and
macOS with `chmod +x ribotic`, and put it in a directory of your `PATH` that you can write
to. From then on `ribotic` checks its own updates.

There are also container images: `ghcr.io/ribotic/cli`, which is small, and
`ghcr.io/ribotic/cli-dev`, with a shell and tools for development in your own project. See
[docs/container.md](docs/container.md).

## Use

| Command | What it does |
| --- | --- |
| `ribotic help [NAME]` | show the commands, or those of a plugin |
| `ribotic version [--licenses]` | print the version, or the licenses of what is in the program |
| `ribotic update [--check] [--version V]` | go to the newest release, or to version V |
| `ribotic plugin list` | show the installed plugins and who signed them |
| `ribotic plugin install NAME[@VERSION]` | install a plugin, or use another version of it |
| `ribotic plugin update [NAME...]` | install the newest version |
| `ribotic plugin verify [NAME...]` | check every installed version |
| `ribotic plugin remove NAME[@VERSION]` | remove a plugin, or a version not in use |
| `ribotic NAME ...` | start a plugin |
| `ribotic NAME@VERSION ...` | start a version that is installed but not in use |

`ribotic` looks for updates only when you ask for it, and sends nothing about you.

An exit code of `ribotic` itself is 1 for an error, 2 for a wrong command line, and 125
when a plugin does not start. Any other code is that of the plugin.

Its files are in `~/.local/share/ribotic` on Linux, `~/Library/Application Support/ribotic`
on macOS and `%LocalAppData%\ribotic` on Windows, or in the directory `RIBOTIC_HOME`.

## Plugins of others

Anybody can make a plugin: see [plugin-sdk](https://github.com/ribotic/plugin-sdk). Its
publisher signs it with a key. You say once that you trust that key, for that plugin only:

    ribotic plugin trust greet --key greet.key.pub
    ribotic plugin install greet --from https://example.com/greet

`--from` can also be a directory. This is the way for your own plugins too, while you
develop them or inside a company. `ribotic plugin untrust greet` takes the trust back.

In the container image `cli` these two commands work only with `RIBOTIC_ALLOW_TRUST=1`, and in
both images there is no `ribotic update`: see [docs/container.md](docs/container.md).

## What is checked

- **Who.** A plugin of Ribotic must be signed by our release workflow on GitHub, for the
  repository of that plugin. The proof is in the public log of
  [Sigstore](https://www.sigstore.dev), and there is no key that can leak. A key that you
  trust never counts for `ribotic` itself or for a plugin of Ribotic.
- **What.** The signature is on a manifest with the SHA-256 of each program. `ribotic`
  checks both at the installation and again at each start.
- **Which.** The name and version in the manifest must be those you asked for. An update
  never goes back to an older version; that happens only when you name the version. A newer
  release of a plugin can block older versions that must not run any more.

What this does not do:

- A signature says who made a plugin, not that it is safe. A plugin runs with your rights.
- It does not protect you from somebody who can already change files as you: they can also
  replace `ribotic`.
- Somebody between you and GitHub can hide that there is a newer release. They cannot give
  you a changed one.

See [SECURITY.md](SECURITY.md) to report a vulnerability.

## Licence

[Apache 2.0](LICENSE).
