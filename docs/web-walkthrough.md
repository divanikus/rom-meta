# From an empty library to a frontend export

This walkthrough uses a sample library. [New platforms use v2](catalog-v2.md).
[Upgrade existing platforms](upgrade-to-v2.md) separately.

## Start and import

```shell
rom-meta init "/path/to/catalog"
rom-meta serve --data-root "/path/to/catalog" --edit
```

Open http://127.0.0.1:8787. Choose **Import your first DAT** or **+**
beside Platforms. Upload a DAT or ZIP, check the counts and select
**Import into library**.

![DAT import plan with card, release and fingerprint counts](images/0.4.0-import.jpg)

## Fetch metadata and artwork

Select platforms, then **Fetch metadata**. Choose providers and media
types. **Review tasks** shows the plan. Start or enqueue the job.

![Fetch metadata with two platforms selected](images/0.4.0-fetch.jpg)

Return to **Operations** after closing the browser. Keep the server running.

## Browse and edit

Choose a game to see its sources, alternate titles and releases.
**Show more** loads the next 100 results.

![Game card with cover, source description and regional title](images/0.4.0-library.jpg)

Choose **Edit card**. Switch tabs to review the draft. **Done** saves
all changes. **Discard** cancels them. Enable history before saving
if you want to undo the edit.

![In-place editing of a source description and card fields](images/0.4.0-edit.jpg)

## Review duplicates

Choose **Merge → Compare**. **Agree & next** and **Keep separate**
queue decisions. **Review decisions** opens the batch for final approval.
Apply the batch to write the changes.

![Side-by-side merge comparison with the proposed result and review progress](images/0.4.0-merge.jpg)

## Choose export settings

Open **Operations → Add job → Export**. Pick ES-DE or LaunchBox and the
ROM and destination folders on the server. Select title and artwork
preferences. **Preview in new tab** shows the profile's effect.

![Saved export profile with title, language and artwork choices](images/0.4.0-profile.jpg)

## Review and apply

Choose **Prepare export plan**. Check uncertain matches and exclude
unwanted files. A suggested game name cannot verify a translation.

![Export review with two filename suggestions awaiting confirmation](images/0.4.0-export-review.jpg)

After edits choose **Update export plan**. Check the resulting changes,
close the frontend and choose **Apply export**.

See [library management](catalog-editing.md) for limits and recovery.
