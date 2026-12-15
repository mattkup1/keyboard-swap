# KeyboardSwap

A tiny Windows tray app that fixes text typed on the wrong keyboard layout (English ⇄ Hebrew).

Typed `asdf` while your keyboard was set to English? Select it and press **Ctrl+Alt+Space** to get `שדגכ`. It works the other way too.

## Usage
1. Run `KeyboardSwap.exe` (it lives in the system tray).
2. Select text in any app.
3. Press **Ctrl+Alt+Space**. The selection is replaced with the converted text.
4. Right-click the tray icon to exit.

If Ctrl+Alt+Space is taken by another program, it falls back to Ctrl+Alt+K, Ctrl+Alt+H, then Ctrl+Alt+Shift+K (the tray tooltip shows which). Or pick your own: `KeyboardSwap.exe -hotkey ctrl+alt+j`.

Direction is detected automatically (more Hebrew letters → English, otherwise → Hebrew). It uses the standard Hebrew (SI-1452) layout. Your clipboard text is restored afterwards.

## Build
```
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o KeyboardSwap.exe .
```
