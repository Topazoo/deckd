# Build a Stream Deck key

Start with one key, one page, or a drawing. Each route works independently. To see the results
before installing anything, [try the interactive demo](https://topazoo.github.io/deckd/).

| I want to… | Start here | What runs |
| --- | --- | --- |
| Show a value from a script | [Script keys](../EXTENDING.md#a-key-without-go-script-keys) | A command that prints JSON |
| Build a Python page | [Python](python/README.md) | Python 3.9+ with `deckd.py` |
| Build a page with JavaScript or TypeScript | [JS and TS](typescript/README.md) | Node 20+ with `deckd.mjs` and optional types |
| Draw a diagram or update a measurement | [Easel](../docs/easel.md) | A script, local chat client or Go program |
| Compile my own extension into deckd | [Go guide](../EXTENDING.md) and [example module](../examples/unread/) | A custom build of deckd |
| Use another language | [Extension protocol](../docs/protocol.md) and [Ruby clock](../examples/tour/utc.rb) | A JSON-RPC client over standard input and output |

## Run a working example

[Download the examples](https://github.com/Topazoo/deckd/releases/download/v0.3.0/deckd-examples.zip)
and extract them into a folder you can edit. This archive keeps the matching libraries next to the scripts.
The [source tree examples](../examples/tour/README.md) instead import from the adjacent `sdk` tree.
Homebrew installs both trees together. Use the same version of the libraries as the host.

```sh
deckd --version
share="$(brew --prefix topazoo/deckd/deckd)/share/deckd"
ls "$share/sdk" "$share/examples/tour"
```

For the Mac installer, use the [bundled CLI](../README.md#mac-installer) and the examples download.
Only the first command above applies to that setup.

1. Pick the timer, meter, test dashboard or UTC clock from the [tour](../examples/tour/README.md).
2. Add just that program to `extensions` in [settings](../docs/settings.md). Use paths to the actual script and runtime on your Mac.
3. Replace one tile name in your Home grid. For example, registering the timer as `timer` makes its key `timer:open`.
   When you use `layouts.home`, edit that instead of `grid`.
4. Save and check `deckd doctor` for the loaded extension and its tile name. Errors go to standard error.
   Standard output carries the protocol.

## What changes when the data changes?

[The test dashboard](../examples/tour/tests.mts) supplies a fraction for each suite. A dial reads
`s.done / s.total`. Stable key identities let the host animate between updates at up to the configured
`frameRate` (60 FPS by default). The [meter](../examples/tour/spectrum.py) splits 25 values over ten
keys. The examples simulate their inputs. Connect your own data where the example computes its values.

[The timer](../examples/tour/timer.py) declares three rows of five keys. Swap Start and Reset in
the layout and their handlers follow. Both the timer and dashboard yield to detected calls.
A page can choose its [meeting behavior](../EXTENDING.md). Easel drawings always defer to meeting controls.

## Draw without a Stream Deck

With the CLI on your PATH, render a built-in example to a local PNG. This works without a chat,
a live plugin or an AWS account.

```sh
deckd easel example night | deckd easel render > night.png
```

To draw your own artwork, use [layered shapes and tap targets](../integrations/deck-easel/references/draw.md).
[Python](python/README.md#draw-custom-easel-boards), [JavaScript](typescript/README.md#custom-easel-drawings)
and [Go](../deck/easel/example_test.go) use the same drawing model. For a standalone client, set
`export DECKD_BIN="$(command -v deckd)"`. For live drawing, enable [Console or Easel](../docs/easel.md#choose-your-host)
and check `deckd easel status` before publishing. Board taps are navigation only.

Install only scripts you trust. Extension programs run as your Mac user and can do work at startup.
Read the [security model](../SECURITY.md) before connecting a real account.
