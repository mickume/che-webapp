# Vendored xterm.js

Unmodified UMD builds from npm, vendored so the terminal works in
air-gapped clusters (no CDN access needed at runtime).

| File           | Package            | Version |
| -------------- | ------------------ | ------- |
| `xterm.js`     | `@xterm/xterm`     | 6.0.0   |
| `xterm.css`    | `@xterm/xterm`     | 6.0.0   |
| `addon-fit.js` | `@xterm/addon-fit` | 0.11.0  |

Both packages are MIT licensed, see `LICENSE` and `LICENSE.addon-fit`.

To update, run `npm pack @xterm/xterm @xterm/addon-fit` and copy
`lib/xterm.js`, `css/xterm.css` and `lib/addon-fit.js` from the tarballs.
