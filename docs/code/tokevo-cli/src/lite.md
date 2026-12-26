# tokevo-cli/src/lite

## admin.rs

The platform-administrator side of a Lite install, over the public API: what `tokevo up` does to reach a working key, and `tokevo admin`, which exposes the same steps and any other documented endpoint. Every command prints JSON.

The provider, price and key flow is the one scripts/onboard/onboard.py runs for the Docker install; both read scripts/onboard/presets.json.

### `DEMO_URL`

The bundled synthetic upstream (launcher.DemoPort).

### `MAX_WAIT`

How long one call waits in all for the request limit to let it through.

### `Preset`

- `pub models: Vec<(String, String, String)>,`: (model, USD in, USD out) per 1M tokens; only the demo has them.

### `ProviderOptions`

- `pub suggested: bool,`: Accept the models and prices the server suggests where none are given.
- `pub auto: bool,`: Every recommended model that answers a test, then fallback and Insights. It includes `suggested` for prices.
- `pub summaries: bool,`: Someone agreed that prompts are summarized.

### `Plan`

A checked provider choice: everything known before the server is asked.

- `price: Option<Price>,`: One price for every model, and prices for single models.
- `connected: Option<String>,`: The provider exists and its saved key is used, so no key is sent or changed.
- `explicit: bool,`: The caller asked for this provider, rather than getting the default.
- `detected: Vec<String>,`: Presets whose key is set in the environment but were not chosen.

### `plan`

Decide the provider from the options and the environment.

Without options: exactly one provider key in the environment together with models means that provider; otherwise the demo, so a first start always ends with a key that works. Keys found and not used are reported, never silently ignored.

### `connected_plans`

The demo and the classifier are left out: neither has models to add. A provider whose models in use are all free is someone's own server, so its new models are free too.

### `publish_all`

One call for many models. The step by step calls of `price_model` would take a long list past the request limit.

### `TESTED_AT_ONCE`

The server tests this many at the same time, so one call stays far below the request timeout.

### `micro_per_1k`

USD per 1M tokens to the catalog's unit, micro-USD per 1K tokens, exactly: the catalog stores whole micro-USD, so at most three decimals.

### `Price`

Micro-USD per unit for each price line, cached input included when known.

### `price_of`

Input and output in USD per 1M tokens. Cached input has no line, so the server counts it at the input price.

### `read_price`

The lines of a price object, when it has both an input and an output price.

### `listed_price`

A price a listing states. Zero both ways is as often "unknown" as "free".

### `REASON`

The reason recorded with every catalog change made here.

### `Checked`

A provider that is ready to be saved.

- `existing: Option<String>,`: Its id, when it is already registered.
- `public_ids: Vec<String>,`: The ids they are expected to get in the catalog.
- `current: Prices,`: What the models in use cost now.

### `ProviderAnswer`

A provider's name and whether it answered.

### `items`

Every list endpoint answers `{data: [...]}`, `{<key>: [...]}` or `[...]`.

### `send`

- `let pause = Duration::from_secs(`: The administrator's own request limit refuses before anything is done, so the same call can follow as soon as the server says.

### `Client::connect`

The administrator: TOKEVO_ADMIN_TOKEN, the TOKEVO_LITE_ADMIN_\* pair, or the sign-in `tokevo up` created. That last one is only ever sent to the install it belongs to. Its session is kept and used again: a person or an agent that runs many commands in a row would otherwise meet the limit on sign-ins and wait.

### `Client::sign_in`

An authenticator code has no place in a command that agents and scripts run, so the command stops and names the token to use. Asking for a code would leave them waiting.

### `Client::organization`

The organization to act in: the oldest shared one, else the person's own. A new install gets a shared one, so that people can be invited to it: the personal one appears a moment after the first sign-in.

- `for _ in 0..300 {`: The directory is filled from core a moment later.

### `Client::add_provider`

Register the provider (or re-sync it), price the models and switch them on. Returns the provider and its models. Safe to repeat.

### `Client::check_provider`

Everything a provider needs before it is saved: it answers, it serves the models and every model has a price.

- `let offered = items(`: Ask the provider what it serves before anything is saved.
- `let current: BTreeMap<String, Price> = match found {`: A model already in use keeps its price unless one is given: repeating the command must not undo what an administrator set.

### `Client::apply`

Bring the install to what a setup file says. Every provider is checked before the first one is saved; nothing outside the file is touched.

### `Client::check_classifier`

The server refuses a routing policy whose classifier is not in the catalog. Asking first means a dry run says so too, and nothing in the file is saved before the refusal.

### `Client::set_routing`

set_routing overlays the file on the saved platform policy, or on the server's defaults when there is none, and saves it only when something differs.

### `Client::infer`

One chat request with the run's tag. It waits when a request limit says so, like `send`, and allows a slow model ten minutes.

### `Client::set_limit`

The monthly limit that stops requests: of each person, or of the organization as a whole. An existing one gets the new amount.

### `Client::provider_rows`

Every offering. The list answers 20 rows unless asked for more, so it is read page by page, in an order that adding rows keeps.

### `Client::active_rows`

The offerings that are switched on, without Tokevo's own router entries.

### `Client::provider_answers`

Ask every active provider for its models, as a request would reach it.

### `Client::publish_discovered`

An install that syncs into the Discovery inbox serves nothing new until it is published: put each chosen model that has no offering yet into the catalog, unpublished. `price_model` then prices it and makes it live.

### `Client::price_model`

Price one provider's offering of a model and switch it on; returns the model's public id. The price goes on the offering itself, which is what usage is costed from.

- `let detail = self.call(`: What the provider charges: the given price, unless the provider reported its own or an administrator set one. Read after pricing: on an install without versioned prices the cost follows the price.

### `describe`

A model with its suggested price, for a message.

### `plain`

An id as it appears in a path, whether the API sends it as text or number.

### `key_models`

The models a key may call, or None when the key itself is refused. Any other failure is not the key's fault, so it never leads to a replacement key.

### `open_wallet`

Reading the balance creates the wallet of the key's organization when it has none. Core reports organizations to billing in the background, so right after `tokevo up --billing` the wallet can still be missing, and billing refuses requests with a 503 until it is there. The answer does not matter: when the read fails, the background report still creates the wallet.

### `onboard`

Bring a running install to a working API key: `{api_key, model, ...}`. An install that already has one, asked for nothing new, is left as it is.

- `let kept = match (plan.explicit, file) {`: A lost key on an install that already serves models needs a key only.
- `result.insert(`: The install works; the provider's own answer says what to change.

### `execute`

- `let planned = match command {`: Checked before signing in: a wrong flag needs no server.

### `suggestions_are_offered_first_and_taken_only_when_accepted`

- `assert_eq!(`: The cached-input price comes along: most of a coding tool's input is cached.

### `a_limit_is_added_once_and_then_only_changed`

- `let other = json!({"id": 1, "scope_kind": "organization", "allocation": "per_user", "enabled": true,`: A budget for one model is somebody else's: it is never taken over.

### `every_page_of_the_model_list_is_read`

- `let (limit, offset) = (value("limit").unwrap_or(20), value("offset").unwrap_or(0));`: Like the server: 20 rows unless asked for more.

## eval.rs

`routing::same`: the server leaves out empty and zero values, so they count as equal to a missing one. Without this, applying the same file again would report a change.

`tokevo admin eval`: score models, or a routing policy, on a test set. It is a client of the public API and has no privileges beyond the administrator's own sign-in.

### `MAX_CANDIDATES`

The server accepts the same number. More would make the run costly and the table unreadable.

### `COST_WAIT`

Usage is written after an answer is sent, so the last rows arrive a moment later. An answer whose cost has not appeared by then is reported as unpriced.

### `JUDGE_RULES`

The judge is told that the answer is data. `Run::judge` puts the answer between two random marks, so an answer cannot pretend to end early.

### `prepare`

Everything that can be wrong with the files or the flags is found here, before signing in and before a request costs money.

### `run`

Routes are asked for only when a draft policy needs them or when the run is saved, because each one is a classifier call.

### `spread`

Runs `count` pieces of work on a few threads and returns the results in order.

### `Run::route`

What the router would do with a case: the model under the draft policy, and the tier and kind of work the classifier saw. A rule can decide without the classifier, and then there is no tier to record.

### `Run::answer`

The draft candidate is served by the model the preview chose, called by its own name. The judge is asked only when the cheaper checks hold: a case that already failed cannot pass.

### `record`

What is uploaded. Details, answers and the client's own totals are left out.

## eval_checks.rs

### `NOTES`

Schema keywords that describe and never restrict. Any other unknown keyword is an error, so that a check never passes because it was not understood.

### `unfenced`

Models often wrap JSON in a code fence. The fence is not part of the answer for the JSON checks.

## eval_set.rs

### `digest`

The hash of what is tested: the parsed content without the list of models, with field order removed. Editing a comment or adding a model keeps runs comparable; changing a case, a parameter or the judge does not.

## doctor.rs

`tokevo doctor`: what is wrong with this machine's Tokevo, and with --fix the repairs that lose nothing. Only an install `tokevo up` made is repaired; a gateway somewhere else is only asked whether it accepts the saved key.

### `SETTLE`

How long a server that is still starting may take before it counts as stuck.

### `Repair`

- `MakePrivate(PathBuf),`: Take the group's and everyone else's access to a file with secrets.
- `Up,`: Everything `tokevo up` does: start, create a key, set up a first model.
- `Restart,`: Stop a server that no longer answers, then `Up`.
- `ConnectCli,`: Give this command line the install's address and working key.

### `check_key`

Whether the key `tokevo up` saved still works.

### `check_catalog`

Providers that answer, and models that have a price.

### `check_cli`

The key `tokevo launch` uses. It is replaced only when it belongs to this install, and only by a key that works.

### `repair_all`

Diagnose, repair and look again: a start can uncover the next problem. A repair that did not help is not tried twice.

### `repairs_run_until_nothing_new_is_found`

- `_ => {`: A repair that did not help must not loop.

## mod.rs

`tokevo up` / `tokevo down`: Tokevo Lite on this machine without Docker.

A Lite bundle (scripts/release/lite-bundle.py) holds the services, the apps and a PostgreSQL. This module fetches it from the release source, starts its `tokevo-lite local` in the background and stops it again; provider, prices and API key are set up through the same admin API the console uses (admin.rs).

```text
<home>/bundles/<version>/   unpacked bundles
<home>/settings.env         the operator's settings; an edit is applied by `tokevo up`
<home>/state.json           ports, bundle and the administrator sign-in (0600)
<home>/session.json         the administrator's last session, used again until it is close to its end (0600)
<home>/credentials.env      TOKEVO_API_KEY and TOKEVO_BASE_URL (0600)
<home>/lite.lock            held by the running launcher; holds its pid
<home>/lite.log             its output
<home>/data, <home>/pg      Lite's own data and the database
```

### `STOP_TIMEOUT`

The launcher drains and stops its services within 40 seconds.

### `Failure`

A failure with the next thing to do, for people and for agents.

### `default_home`

Where the install lives. PostgreSQL refuses to run as root, so for root it runs as another user, which cannot enter /root: root gets a system path.

### `bundle_asset`

The release asset for this machine, or why there is none.

### `Install::port`

A port: the environment, then what the last start used, then the default.

### `Install::running_pid`

The running launcher's pid. The launcher holds a lock on the file for its whole life, so a stale pid is never mistaken for a running one.

### `Install::ensure_bundle`

The bundle to run, installing one when needed. True when it replaced or added one.

### `Install::unpack`

Unpack beside the final place while the archive arrives, and rename once it is complete and has the published checksum, so an interrupted or altered download is never taken for a bundle.

- `make_enterable(&bundles)?;`: The database runs as another user when this is root.
- `self.stop()?;`: Replacing the files under a running install would break it.

### `Install::drop_old_bundles`

Bundles other than the one in use, once a new one has started.

### `Install::start`

- `self.save()?;`: Saved before the start: the first start creates this administrator.
- `for preset in admin::presets() {`: Provider keys reach Lite through its admin API, encrypted at rest, never through a long-lived process environment.

### `Install::settings_changed`

Whether settings.env was edited after the launcher took its lock.

### `Install::runs_another_bundle`

Whether the running server was started from a bundle other than this.

### `Install::stop`

Ask the running launcher to stop and wait for it. False: not running.

### `untar`

Feed a .tar.gz to `tar` as it is read. Returns the SHA-256 of all of it and whether `tar` succeeded; an error means it could not be read to its end.

- `let report = std::thread::spawn(move || {`: Read aside, so that a `tar` with much to report never blocks.
- `if let Some(pipe) = &mut stdin {`: `tar` may stop at the archive's end mark or at an error; its exit status says which.

### `fatal_line`

The launcher's own last error, without its log prefix.

### `UpOptions`

- `pub billing: Option<bool>,`: Switch billing on or off; None keeps what the install has.
- `pub file: Option<PathBuf>,`: A setup file to apply once it runs (setup_file.rs).

### `up`

- `let plan = admin::plan(&options.provider, &|name| std::env::var(name).ok())?;`: A wrong flag fails before anything is downloaded or started.
- `if let Some(bundle) = install.text("started_from") {`: Said before anything stops.
- `if install.stop()? {`: Billing is a program beside the others, so it needs a restart.

### `connect_cli`

Point a CLI with no saved sign-in at this install, so `tokevo launch` works next. An existing sign-in is never replaced.

### `a_bundle_directory_other_than_the_running_one_needs_a_restart`

- `assert!(install.runs_another_bundle(Path::new("/b/one")));`: A server started before the bundle was recorded counts as another.

### `small_bundle`

A .tar.gz with the files a bundle is recognized by.

## routing.rs

### `SERVER_FIELDS`

What the server adds to a stored policy. Everything else is sent back, settings this version does not know included, because a save replaces the whole policy.

### `ignored`

A server that predates a setting drops it without a word. The answer to the save shows it, and the command then fails rather than report success.

### `Routing::policy`

policy builds the body to save. A tier takes the description and strengths of the saved tier of that name, else of the default one.

## setup_file.rs

The setup file (tokevo.yaml): the providers, models, prices and monthly limits an install should have. Applying it again changes only what differs, and nothing that is missing from it is ever removed.

### `Limits`

USD per calendar month. A request that would pass one is refused.

### `Amount`

An amount as it was written, so 0.1 stays 0.1.

### `SetupFile`

A checked setup file: every key and price it names is there.

- `pub(super) limits: Vec<(&'static str, String)>,`: (allocation, USD per month)

### `usd`

A monthly amount in its shortest form: "50.00" and "50" are the same limit.
