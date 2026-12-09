# The devmesh panel (`dm ui`)

The mesh in a browser tab: which machines are on, wake/suspend/power off, doors into phones,
ports, devices and approvals. It is a small Go server that listens on **this device only**
(`127.0.0.1`) and does what the `dm` command does, as the user who started it. It covers
devmesh itself; terminals and agents stay with Herdr.

```sh
make ui                      # build ui/bin/dm-ui for this machine
dm ui                        # open it, signed in (starts it in the background if needed)
dm ui link | status | stop   # a sign-in link | is it running | stop it
dm ui serve                  # run it in this terminal (what the service runs)
dm ui serve --demo machine   # made-up devices, no mesh needed (also: --demo phone)
make ui-check                # gofmt + go vet + go test -race
```

Installed with the client, it is kept running on every device at
`http://devmesh.localhost:7373`: a systemd user unit on Linux
(`client/systemd-user/devmesh-ui.service`), a launchd agent on macOS, and on Android the Termux
shell hook plus a Termux:Boot script (`client/lib/bootstrap_*.sh`, `client/shell/devmesh.sh`).

No dependencies beyond the Go standard library, and no build step for the front end.

## How it fits together

```
browser ── HTTP on 127.0.0.1 ──> dm-ui (Go) ── exec ──> dm _ui <verb> ... ──> ssh / hub / machines
            pages, fragments,     internal/server        client/lib/dm_ui.sh
            JSON actions          internal/dmcli
```

- **`dm _ui`** (`client/lib/dm_ui.sh`) is the only thing the server ever runs: non-interactive,
  validated arguments, rows of tab-separated fields. The logic and its checks stay in the shell
  client, with its own tests (`tests/client_ui.bats`).
- **The server** renders HTML with `html/template` (everything is escaped), serves fragments
  that the page refreshes, and takes changes as JSON.
- **The browser** runs a few small ES modules that wire behaviour to `data-*` attributes.

## Layout

```
ui/
  cmd/dm-ui/            the program: flags, start, the one-time link
  internal/
    mesh/               what the panel knows about a mesh; the Backend interface; validation
    dmcli/              Backend that runs "dm _ui" and parses its rows strictly
    demo/               Backend with made-up devices (--demo, and the server's tests)
    fleet/              a recent picture of every device, so pages never wait for the network
    recall/             the last answer to every other question, refreshed in the background
    outbox/             files waiting to be sent to a machine
    updater/            keeps devmesh current on phones and Macs
    auth/               secret, one-time links, sessions, CSRF tokens, rate limit
    audit/              a record of every change
    i18n/               the words: locales/en.json (reference), locales/es.json
    config/             command line and environment
    server/             routes, protections, one handlers_*.go per section, view models
  web/
    templates/
      layouts/          page frames (base: signed in; bare: before signing in)
      partials/         head, navigation, icon sprite
      pages/            one file per page
      fragments/        the parts of a page that refresh on their own
      dialogs/          confirmations and forms
    static/
      css/              tokens.css, base.css, layout.css, components/*.css, pages/*.css
      js/               one module per concern (actions, dialogs, partials, toast, ...)
      icons/            the app icon
  tools/genicons/       draws the PNG icons
```

A page never waits for `dm`. It is drawn from what `fleet` and `recall` remember; the part of
the page that refreshes (`data-partial`) gets the same answer plus an `X-DM-Refreshing` header
when it is being asked again, and looks again shortly. An action that knows what it changed
writes that into the cache (`recall.Set`) so it shows at once, and marks it old (`Forget`).

Rules the tests enforce:

- No inline script or style, no event-handler attributes, nothing loaded from another origin:
  the Content-Security-Policy forbids them, so a template that used one would break.
- Every sentence a person reads is in `internal/i18n/locales/`, in every language.
- Colours, sizes and timings are tokens (`static/css/tokens.css`); components use tokens only.

## Adding something

A new action is four small steps, in this order:

1. a verb in `client/lib/dm_ui.sh` (+ a test in `tests/client_ui.bats`);
2. a method on `mesh.Backend`, implemented in `dmcli` and `demo`;
3. a handler in `internal/server/handlers_<section>.go`, registered in `server.go` with
   `s.action(...)` (which adds the origin, CSRF, rate-limit and audit steps);
4. a button or form with `data-action="/api/..."` in a template, and its sentences in the
   catalogs.

## Security, in short

See `docs/SECURITY-MODEL.md` ("The web panel"). The panel listens on the loopback address only,
refuses to run as root, opens with a one-time link that only someone at this device's terminal
can get, answers only requests addressed to this device, accepts changes only from its own
pages (same origin, JSON, a per-session token), asks twice for what cannot be undone, and
writes every change to `audit.log` in its state directory.
