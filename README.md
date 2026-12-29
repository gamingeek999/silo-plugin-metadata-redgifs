# RedGifs metadata for Silo

Describes clips saved from redgifs.com in Silo's movie libraries. No account or key is needed.

It fills in the description, date, tags, creator and picture. A clip is found by its ID in the file name, so a
match is exact. Deleted clips are not found.

## File names

The ID is three words in one, in either form. All of these work:

    HappySampleOtter.mp4
    HappySampleOtter-mobile.mp4
    redgifs_happysampleotter.mp4
    jane_sample - happysampleotter.mp4
    Tea in the rain [happysampleotter].mp4

Without an ID a file is left unmatched. Use Match on the item in Silo and paste the clip's redgifs.com link, or
search for `redgifs` and a few words.

In the Match dialog the exact clip comes first. A few others by the same creator follow it, marked "(RedGifs, …)",
because Silo does not accept a result that has nothing to be compared with.

## Titles

Clips have no title of their own. The plugin takes the first line of the description, unless it is an advert;
then the title in the file name; then the main tags, as in "Rain, Garden, Tea by jane_sample".

The creator is the studio, and also the performer when the site has verified them.

## Install

1. In Silo's admin plugin page, add this repository:
   `https://raw.githubusercontent.com/gamingeek999/silo-plugin-metadata-redgifs/main/index.json`
2. Install **RedGifs Metadata** from the catalog. Silo then updates it from here.
3. In the library's movie provider chain, turn it on and turn TMDB, TVDB and other general providers off.
   If one of them returns anything at all for a file, Silo ignores this plugin's results.
4. Refresh the library's unmatched items.

It is off by default in other libraries.

## Develop

`go test ./...` runs offline. `REDGIFS_LIVE='name|name' go test -run TestLive -v .` asks the real site.
`sh build.sh` builds `dist/` and writes `index.json`, the catalog Silo reads. To release, raise `version` in
`manifest.json`, commit, and run `sh release.sh`.
