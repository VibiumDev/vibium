---
name: phone
description: Drive a real iPhone or Android phone with Vibium, through a Vibium Station or a Roadie. Use to install Vibium, connect to the user's phone, tap, type, read the screen, and test its speaker and microphone with say and listen.
---

# Real phones with Vibium

Vibium drives a real phone from the outside. You see it as screenshots. You
act on it with taps, swipes and keys. You hear it with `vibium listen` and
speak into its microphone with `vibium say`.

The phone belongs to the user and may be signed in to their accounts. Do only
what they asked. Ask before you send a message, place a call, buy something,
or change a setting.

## 1. Install

```sh
npm install -g vibium
vibium --version
```

`vibium say` and `vibium listen` need 26.11 or newer.
`vibium setup --non-interactive` adds a local browser and agent skills. A
phone does not need the browser.

## 2. Connect

Two environment variables say where the phone is:

| Variable | Through a station | Straight to a Roadie |
|---|---|---|
| `VIBIUM_CONNECT_URL` | `wss://<station>/session` | `ws://<roadie>:8080/session` |
| `VIBIUM_CONNECT_API_KEY` | An API token, `stk_…`, from the user's Account page on the station | The token `roadie token` prints |

Check that both are set, without printing the token:

```sh
[ -n "$VIBIUM_CONNECT_URL" ] && [ -n "$VIBIUM_CONNECT_API_KEY" ] && echo ready || echo missing
```

If either is missing, stop here and do no other steps. Ask the user to set both
in the shell that starts you, then restart you:

```sh
export VIBIUM_CONNECT_URL=wss://example.vibium.cloud/session   # their station's address
export VIBIUM_CONNECT_API_KEY=stk_...
```

The station's address is the one they open in a browser to see the phone.
Vibium does not read these two from `ai.env`. The user MUST NOT paste the token
into the chat. If they have no phone yet, send them to
https://vibium.com/contact.

**With `VIBIUM_CONNECT_URL` unset, Vibium opens a browser on this computer
instead.** The commands still work, so a test can pass without touching the
phone. Never report a result from a local browser as the phone's.

Use a session of your own, and look at the screen before anything else:

```sh
export VIBIUM_SESSION=phone
vibium start                      # Connected to wss://…
vibium screenshot -o phone.jpg    # look at it: is this a phone?
```

If your shell does not keep variables between commands, put `--session phone`
on every command.

| Error | What to do |
|---|---|
| `held by …, place 1 in line` | Someone else has the phone. Tell the user. |
| `no device is online` | The phone's rig is offline. Tell the user. |
| `this token may only view` | The user needs a token that can control the phone. |
| Connection refused, or the socket closes | Check the address. A session ends after five idle minutes; start again. |

One session drives the phone at a time. Use the CLI or the MCP server, not
both at once. Run `vibium stop` when you finish, to give the phone back.

### MCP

The server is `npx -y vibium mcp`, for example
`claude mcp add vibium -- npx -y vibium mcp`. It reads the same two variables,
so it must be started with them set. The tools for a phone are
`browser_start`, `browser_screenshot`, `browser_tap`, `browser_long_press`,
`browser_keys`, `browser_type`, `vibium_say` and `vibium_listen`.

## 3. Drive the phone

A phone has no page to inspect. `map`, `text`, `eval`, `go` and CSS selectors
do not apply. Work in a loop: screenshot, look, act, screenshot.

```sh
vibium screenshot -o phone.jpg    # Roadie's screenshots are JPEG
vibium tap 222 600                # pixels of the screenshot
vibium type "hello"               # into whatever has focus
vibium keys Enter
vibium swipe up --from bottom     # home
```

- Read tap coordinates off the latest screenshot.
- On an iPhone, `vibium keys Meta+h` is Home, `Meta+Space` opens Search, and
  `Shift` wakes the screen.
- If the phone is locked, ask the user to unlock it. Do not ask for the
  passcode.
- To keep evidence, run `vibium record start -o run.zip` first and
  `vibium record stop` at the end.

## 4. Speech

```sh
vibium ready speech
```

This tests say and listen on this computer, without the phone. On a Mac, say
works with no setup. Listen needs a provider. If listen is `not_configured`,
ask the user to run `vibium setup ai` in their own terminal and choose OpenAI,
or to set up a local engine (`vibium listen --help`). Vibium loads
`~/.config/vibium/ai.env` by itself. Do not write keys to it or print it.

## 5. Soundcheck: test the speaker and microphone

https://soundcheck.vibium.dev records the phone's microphone for 8 seconds,
then plays the recording through its speaker.

1. Open the phone's browser, tap its address bar, and enter
   `https://soundcheck.vibium.dev/?seconds=15` with `vibium type` and
   `vibium keys Enter`. The longer recording leaves time for `say` to start.
2. Take a screenshot. Find the **Mic** button and tap it.
3. Take a screenshot. If the phone asks to use the microphone, allow it. The
   user asked for this test.
4. Speak right away, then listen. Run both in one command, with no screenshot
   between them:

   ```sh
   vibium say "Come here, Watson" && vibium listen --timeout 30000
   ```

   `listen` hears from the end of `say`, so it does not miss the playback or
   count your own words.

5. Take a screenshot of the result.

The test passes only if `listen` returns the words you said. Wording and
punctuation may differ slightly. Report the exact transcript.

- `no_speech` from `listen`: nothing was heard. Check the screenshot.
- `Recorded silence` on the page: the phone's microphone got nothing.
- The page played back but `listen` heard nothing: check the phone's volume.

Report which phone you used and what you saw and heard. If you could not
reach the phone, say so. Do not substitute another test.

## No phone yet?

https://vibium.com and https://vibium.com/playground have a simulated phone.
Its sound is simulated too, so it proves nothing about a real one. Its tools
are listed at https://vibium.com/webmcp.md.

## Limits

Use Vibium only with software and accounts the user owns or is authorized to
test.
