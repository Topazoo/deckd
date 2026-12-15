# Keys from the deckd tour

These four extensions run locally. The test results and meter readings are simulated. No credentials, network calls or microphone access are needed.

## Try one

The [examples download](https://github.com/Topazoo/deckd/releases/download/v0.3.0/deckd-examples.zip)
works with the [Mac installer](../../README.md#mac-installer). It has a flat folder with the SDKs beside the scripts.
In the source tree or Homebrew package, keep `examples/tour` beside its matching SDK tree.
After installing with Homebrew you can find this folder by running the following command.

```sh
echo "$(brew --prefix topazoo/deckd/deckd)/share/deckd/examples/tour"
```

In `~/.config/deckd/config.json`, add the example you want to your existing `extensions` object. Replace `/path/to/tour` with the folder above. Use Python 3.9+, Node 20+ or Ruby, depending on the example. If you keep your runtime outside the usual install locations, use the full path from `command -v python3`, `command -v node` or `command -v ruby`.

```json
{
  "extensions": {
    "timer": {"command": ["python3", "/path/to/tour/timer.py"]},
    "tests": {"command": ["node", "/path/to/tour/tests.mjs"]},
    "spectrum": {"command": ["python3", "/path/to/tour/spectrum.py"]},
    "utc": {"command": ["ruby", "/path/to/tour/utc.rb"]}
  }
}
```

Replace one cell in `grid` or `layouts.home` with the tile name below. For example, change `"consolefun"` to `"timer:open"` to put Focus where Fun was. If you have no custom grid, add `"place": {"timer:open": "blank"}` to use the first empty spot. Run `deckd doctor` to check the registration.

| Tile | What to try |
| --- | --- |
| `timer:open` | Choose 25, tap Start and watch the dial count down. Tap Pause to change the duration. Hold Reset to restore the preset. |
| `tests:open` | Watch five suites progress through 236 simulated tests. Tap Replay to start again. |
| `spectrum:open` | Watch 25 bars animate across ten keys. The simulation pauses when the page is hidden. |
| `utc:clock` | See UTC on Home. The bar fills as the minute passes. |

## Make it yours

Edit a working copy so upgrades leave your changes alone. Keep the `examples/tour` and `sdk` directories in the same relative positions or adjust the imports.

- In [timer.py](timer.py), swap `Start` and `Reset` at the ends of the first and last rows of `Focus.layout`. Start moves to the bottom right and Reset keeps its hold action.
- In [tests.mts](tests.mts), replace the simulated suite counts with your test runner's values. Each dial uses `s.done / s.total`. Rebuild the included [tests.mjs](tests.mjs) here with `tsc --strict --target es2022 --module nodenext tests.mts`.
- In [spectrum.py](spectrum.py), replace `signal(t)` with 25 readings from 0 to 1. The two rows of `Bars` form a single display.
- [utc.rb](utc.rb) uses Ruby's JSON library to speak the [extension protocol](../../docs/protocol.md) directly. Change `show_clock` to display another time or date format.
