# White-labelling theme

keelgate lets you customise your install to look and feel like your own brand. A theme sets the product name, colours, logo, favicon and fonts across the dashboard. Agents and tools use the same product name in the text they produce. A deployment has one theme.

The following guide assumes keelgate is already installed. See [Deploying keelgate](deployment.md) for the install.

## Write the theme document

```yaml
keelgateVersion: "0.11.0"
productName: Northwind Agents
tokens:
  --hades-raw-100:
    dark: "#0b1020"
    light: "#f4f6fb"
slots:
  logo:
    dark: https://assets.northwind.example/brand/2026-10/logo-dark.svg
    light: https://assets.northwind.example/brand/2026-10/logo-light.svg
  favicon:
    dark: https://assets.northwind.example/brand/2026-10/favicon-dark.svg
    light: https://assets.northwind.example/brand/2026-10/favicon-light.svg
  font.sans: https://assets.northwind.example/brand/2026-10/inter.woff2
  font.mono: https://assets.northwind.example/brand/2026-10/northwind-mono.woff2
```

- **`keelgateVersion`:** the release the theme is written against. It is required. Write it as a quoted `MAJOR.MINOR.PATCH`, such as `"0.11.0"`. keelgate currently only guarantees a theme's compatibility with the exact release it was written against. A theme written for a different release may require edits.
- **`productName`:** the name shown in place of keelgate. It takes up to 40 letters, digits, spaces and `. - & '`.
- **`tokens`:** design tokens, each with a `dark` and a `light` value. The `manifest.json` on each GitHub release lists every token and its format. A mode you leave out uses the keelgate default.
- **`slots`:** the asset URLs. `logo` and `favicon` take a `dark` and a `light` URL. `font.sans` and `font.mono` take one URL each.

## Host the assets

Each visitor's browser loads the slot URLs directly, including on the login page. Host the files on any HTTPS host your users can reach, such as an object store behind a CDN. Logos and favicons must be `.svg` files. Fonts must be `.woff2` files.

keelgate validates the form of each URL. It does not fetch the files. After a change, check the pages for broken images or fallback fonts.

- Serve fonts with an `Access-Control-Allow-Origin` header for your frontend's origin. Without it, the browser shows the keelgate font.
- Give a replaced file a new URL. Browsers and CDNs keep serving the old file from an unchanged URL. The dated paths in the example follow this pattern.

## Change it in the console

A platform admin can save the product name and the theme under **Platform › Settings**, with no restart. The same page sets how long events are kept and the sizes of environments. The console, the sign-in page, agents, tools and services use a change within a minute. A session container that is already running keeps the old name, and so does the GitHub App that was made under it.

To change the theme, paste the document, load it from a file or fill in the common fields, then select **Check and preview**. The console lists every fault and draws the page with the theme, for you only. Press Escape or reload to end the preview. **Save theme** is available once the document passes. **Restore default theme** removes it.

A saved name replaces the `productName` of the theme. A theme file that you mount wins over a saved theme as a whole, and the page says so.

### Undo a theme that cannot be read

Open `https://<your-host>/settings/platform?theme=default`. It draws that page with the default theme, for your browser only, and you can replace or restore the saved theme. It works from the sign-in page too.

If a saved theme stops passing after an upgrade, the console shows the default theme and the settings page lists the faults. If the identity service does not answer, the console keeps the last theme it read.

### Use the API

| Route | Does |
| --- | --- |
| `GET /api/v1/identity/platform-settings` | Lists the settings `product_name`, `theme`, `event_retention_days`, `environment_sizes`, `disabled_software` and `accepted_terms`, each with its value, default, source (`default`, `console` or `file`), version and who changed it |
| `PUT /api/v1/identity/platform-settings/{key}` | Saves `{"value": …, "version": …}`, where `version` is the one you read. A later change in between answers `409` |
| `DELETE /api/v1/identity/platform-settings/{key}` | Goes back to the default |

Reading needs `platform:settings:read` and changing `platform:settings:write`, which `platform-admin` holds. These settings hold for every tenant, so your tenant must be the only one of the install, or its [`KeelgateTenant` file](tenants.md) must set `managesPlatform: true`.

`disabled_software` lists the software an environment may not name, such as `["mysql"]`. `accepted_terms` lists the entries whose publisher's terms you accept: an entry with terms is off until it is there. In `environment_sizes`, an empty dimension of `max` is automatic: what the server can run.

A name set in `config/internal.platform.brand.yaml` of the bundle wins: it is shown as `file` and the API refuses to change it.

The API checks only that a saved theme is text of at most 64 KiB. The console checks the rules of a theme when you save it there and again each time it loads it.

## Install the theme as a file

Use a file when the theme belongs to your deployment's configuration. The theme then has two parts: the console reads the theme file, and the other services read the product name.

1.  Save the document as `theme/theme.yaml` next to `compose.yaml`. The file must have that name. It must be readable by every user.

2.  Mount the folder into the console in a `compose.override.yaml` next to `compose.yaml`. Compose reads that file by itself.

    ```yaml
    services:
      frontend:
        volumes:
          - ./theme:/etc/keelgate/theme:ro
    ```

3.  Set the same product name for agents, tools and services: save it as above, or add it to `config/internal.platform.brand.yaml` of the bundle.

    ```yaml
    productName: Northwind Agents
    ```

4.  Check the document:

    ```powershell
    docker compose run --rm --no-deps frontend node /app/validate-theme.mjs /etc/keelgate/theme/theme.yaml
    ```

    The output lists every fault and every entry the release ignores. Each colour pair below its contrast minimum gets a `warning:` line. A theme that sets only some of `productName`, `logo` and `favicon` also gets a warning, because visitors would see a mix of both brands. Warnings do not stop the theme. A fault does, and the command exits with code 1.

5.  Recreate the services:

    ```powershell
    docker compose up -d --force-recreate --wait
    ```

Run the check before every restart. With an invalid theme the console serves no page, and `docker compose logs frontend` shows the faults. To go back, restore the previous files and recreate the services again.

## References

- [White-labelling theme](../adr/2026-10-12-white-labelling-theme.md): how a theme reaches a deployment, and where it is validated.
