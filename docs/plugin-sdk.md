# Plugin SDK and permissions

JukaHub has two kinds of plugins:

- **Legacy script plugins** use `entry` and a `.sh` or `.py` script. They keep
  the old manifest and the old `network`, `files`, `programs` and `settings`
  permissions. See [PLUGINS.md](PLUGINS.md).
- **Go SDK plugins** use `entrypoint` and `sdk_version`, and build against the
  public package `jukahub/JukaHub/pkg/sdk`. Every capability call goes through a
  permission-checking shim.

The manifest changes are additive. A plugin without a `permissions` field gets
the safe default: no network, no controller, no microphone, no notifications, no
background work, and filesystem access only inside its own plugin folder.

## Manifest

A Go SDK plugin keeps its manifest in `plugin.json`:

```json
{
  "name": "hello-sdk",
  "title": "Hello SDK",
  "version": "1.0.0",
  "entrypoint": "main.go",
  "sdk_version": 1,
  "capabilities": ["network", "settings", "storage", "events"],
  "permissions": ["network"],
  "enabled": false
}
```

| Field | Meaning |
|-------|---------|
| `name` | Folder name and plugin id. |
| `entrypoint` | Source entry file for the plugin build. Legacy plugins use `entry` instead. |
| `sdk_version` | SDK version the plugin was written for. This build implements version `1`; a newer number is listed as a problem and is not loaded. |
| `capabilities` | Optional list of SDK features the plugin uses, such as `network`, `settings`, `storage` and `events`. It is informational; access is still controlled by `permissions`. |
| `permissions` | Capabilities the plugin asks for. A missing field means no permissions. |
| `enabled` | Default on/off state. The user's stored choice wins. |

The rest of the manifest, such as `title`, `version`, `author`,
`description`, `config` and `actions`, stays compatible with older JukaHub
versions. The signed package format does not change; these are extra JSON
fields.

## Permissions

The manifest can ask for these permissions:

| Permission | What it allows |
|------------|----------------|
| `network` | HTTP requests through the guarded HTTP client. |
| `fs.read:<path>` | Read, stat and list files under `<path>`. |
| `fs.write:<path>` | Write, create and remove files under `<path>`. |
| `controller` | Read controller buttons and sticks. |
| `microphone` | Open the microphone and read sound. |
| `notifications` | Show messages on screen. |
| `background` | Start work that continues after the call returns. |

`<path>` can be absolute or relative to the plugin folder. Parent segments
(`..`) and empty paths are rejected. Symlinks are resolved before the folder
check, so a link cannot step outside a granted path.

The plugin's own folder is always readable and writable without an extra
permission. Everything else is denied by default.

### Enforcement

All SDK access goes through `sdk.Guard`:

- `ctx.HTTPClient()` checks `network` on every request. Without it, no
  connection starts and the call returns a `*sdk.PermissionError`.
- `ctx.ReadFile`, `ctx.WriteFile`, `ctx.ReadDir` and `ctx.Remove` check the
  folder first.
- `ctx.Controller()` checks `controller` before returning the controller shim.
- `ctx.Microphone()` checks `microphone` before returning the microphone shim.
- `ctx.Notify()` checks `notifications`.
- `ctx.RunBackground()` checks `background` before starting the goroutine.

A denied call returns a clear error at call time. It is not a silent failure.
The error wraps `sdk.ErrPermissionDenied` and names the plugin, the needed
permission and the action. For example:

```text
plugin "hello-sdk" needs permission "network" to make an HTTP GET request to http://127.0.0.1:8080
```

Each denial is also sent to the host's `LogDenial` hook. JukaHub writes it to
the diagnostics log with category `plugins`. The SDK guard keeps a short
in-memory list in `Guard.Denials()` for tests and diagnostics.

A permission is granted only when the host passes it in
`LoadOptions.Granted`. A nil slice is a standalone-harness convenience that
uses the manifest request; JukaHub always passes the stored consent list, and
uses an explicit empty slice for a revoked plugin.

## Install consent and revoking

When the user installs a plugin from **Community → Plugin catalog**, JukaHub
opens a consent card before copying the files. The card lists every declared
permission with a one-line explanation. The user chooses **Install and allow**
or **Cancel**. The safe choice, Cancel, has the initial focus.

On **Install and allow**, JukaHub copies the plugin and stores the granted
permission list in the user config under the `pluginPermissions` custom
variable. If the plugin is switched on later, the Plugins page does not ask for
those permissions again. If a new version asks for more, switching it on asks
for the missing permissions.

To revoke, open **Settings → Plugins** and choose **Revoke permissions for
<plugin>**. Confirm the sheet. JukaHub removes the stored grants and rescans.
The next load unloads the old SDK plugin instance and loads the plugin again
with an empty (or reduced) permission set. Any call that needed a revoked
permission then returns a permission error. Revoking does not delete the
plugin folder or its storage.

Legacy scripts keep the old behavior: the Linux handheld can block their
network with a network namespace, but `files`, `programs` and `settings` remain
a declaration, not a wall.

## SDK lifecycle

Import only the public package:

```go
import "jukahub/JukaHub/pkg/sdk"
```

Implement `sdk.Plugin`:

```go
type Plugin interface {
    OnLoad(ctx context.Context) error
    OnUnload(ctx context.Context) error
    OnEvent(event sdk.Event)
}
```

Embed `sdk.BasePlugin` to get no-op defaults for the hooks you do not use.

`OnLoad` and `OnUnload` receive a standard `context.Context`. Call
`sdk.FromContext(ctx)` to get the plugin's `*sdk.Context`. The context carries:

- `Manifest` and `Dir` (the plugin folder);
- `Guard` for permission checks;
- `UI` for settings pages;
- `Store` for plugin-owned key-value storage;
- `Events` for event subscriptions.

`OnLoad` runs after the permission guard, store, UI and event registry are
built. If it returns an error, JukaHub calls `OnUnload` and does not keep the
plugin loaded. `OnUnload` runs when the plugin is switched off, deleted or
unloaded by a permission change.

## Guarded capabilities

```go
func (p *MyPlugin) OnLoad(goCtx context.Context) error {
    ctx := sdk.FromContext(goCtx)

    // Network: returns *sdk.PermissionError without "network".
    resp, err := ctx.HTTPClient().Get("https://example.org/data")
    if err != nil {
        return err
    }
    defer resp.Body.Close()

    // Files: the plugin folder is allowed; outside needs fs.read:/fs.write:.
    data, err := ctx.ReadFile("inside.txt")

    // Controller, microphone and notifications.
    ctrl, err := ctx.Controller()
    state, err := ctrl.State()
    mic, err := ctx.Microphone()
    err = ctx.Notify("Title", "Body")

    // Background work needs "background".
    err = ctx.RunBackground(goCtx, "sync", func(ctx context.Context) {
        // do slow work
    })
    return nil
}
```

When a permission is granted but the host has no provider (for example no
controller is connected, or no microphone exists), the call returns
`sdk.ErrUnavailable`. That is different from a permission error.

## UI settings pages

Register a settings page in `OnLoad`:

```go
ctx.UI.RegisterSettingsPage(sdk.SettingsPage{
    ID:    "main",
    Title: "My Settings",
    Widgets: []sdk.Widget{
        sdk.ToggleWidget("enabled", "Enabled", true, func(on bool) {
            // store or apply the new value
        }),
        sdk.ListWidget("mode", "Mode", []string{"Fast", "Quiet"}, "Fast", func(value string) {
            // use the chosen value
        }),
        sdk.ButtonWidget("save", "Save now", func() {
            // run the action
        }),
    },
})
```

A page needs an id and at least one widget. Widget ids must be unique in the
page. The three widget kinds are:

- **Toggle**: a switch with a boolean value and an `OnToggle` callback.
- **List**: a choice from `Options` with a selected value and an `OnSelect`
  callback.
- **Button**: a push button with an `OnPress` callback.

JukaHub shows each registered page as a row in **Settings → Plugins**. The row
opens the shared details sheet (`tbxOpenSheet`) with the page title, current
values and one button per widget plus **Close**. Toggle and list presses cycle
their value and call the plugin callback; button presses call `OnPress`. The
host writes the changed value back with `Runtime.UpdateSettingsPage` so the
next open shows the new state. The page uses the existing sheet, fonts and
button primitives; a plugin does not draw pixels itself.

## Storage

`ctx.Store` is a namespaced key-value store in the plugin-owned folder
`<plugin folder>/.sdk-data/store.json`. It needs no filesystem permission and
never leaves the plugin folder.

```go
_ = ctx.Store.Set("greeting", "Hello")
if value, ok := ctx.Store.Get("greeting"); ok {
    // use value
}
_ = ctx.Store.Delete("greeting")
keys := ctx.Store.Keys()
```

Values are strings. Writes are atomic (temporary file then rename), the file
mode is `0600`, and the store reloads from disk when the plugin loads again.
Separate plugins have separate folders, so keys never collide.

## Events

Subscribe during `OnLoad`:

```go
if err := ctx.Events.Subscribe(sdk.EventAppLaunched); err != nil {
    return err
}
```

The SDK sends three events to subscribed plugins through `OnEvent`:

| Event | When | Data |
|-------|------|------|
| `app.launched` | After the first plugin scan at startup. | none |
| `game.exited` | After a launched game exits. | `title`, `system`, `launcher`, optional `error` |
| `session.profile_changed` | When the active session profile changes. | `from`, `to` |

Use `event.Name`, `event.Time` and `event.Value("key")` (or `event.Data`) inside
`OnEvent`. An unknown event name returns an error from `Subscribe`. A plugin
that did not subscribe is not called. `Runtime.Emit`/`Runtime.EmitName` fill in
the time and deliver the event to every subscribed loaded plugin.

## Running the Hello World sample

The sample lives in `examples/hello-sdk-plugin`. Its manifest requests one
permission: `network`. Run it from that folder:

```sh
cd examples/hello-sdk-plugin
go run .
```

The demo starts a local HTTP server, loads the plugin with `network`, triggers
`app.launched`, checks storage and the settings page, and then loads the same
plugin with no granted permissions. The second load fails with a clear
permission error and makes no server request. The sample imports only
`jukahub/JukaHub/pkg/sdk`; the `replace` line points at `../../player`.

## Building an SDK plugin into JukaHub

Go cannot load arbitrary Go source at runtime. A Go SDK plugin is therefore a
build-time module: compile the plugin against `pkg/sdk` and register its
factory with the player's `RegisterSDKPlugin("<folder name>", factory)` from
the build that includes it. On scan, JukaHub finds the folder's `plugin.json`,
checks `sdk_version` and the credentials, applies the stored permissions, and
loads the plugin through `sdk.Runtime`. A folder with `sdk_version` but no
matching factory is listed with the problem "Go SDK plugin: no matching build
in this JukaHub".

The SDK exposes no internal JukaHub packages. The player adapts its own
controller, microphone, notifications, UI and diagnostics behind `sdk.Host`
hooks in `plugsdk.go`.

## Backward compatibility

- Existing manifests without `permissions`, `entrypoint`, `sdk_version` or
  `capabilities` parse and load as before.
- Old permission names `network`, `files`, `programs` and `settings` are still
  accepted. `network` is shared with the new model; `files` also allows
  filesystem access through the SDK guard.
- Unknown permission names are ignored and listed on the plugin card; they
  never grant access.
- Existing script plugins keep their runner and network sandbox. A manifest
  without `permissions` gets the safe default: no network and no filesystem
  access outside its folder.
