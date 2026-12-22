#!/bin/sh
set -eu

case "${1:-}" in
  open | count) ;;
  *)
    echo "usage: stats.sh open|count" >&2
    exit 2
    ;;
esac

CATEGORY=${CATEGORY:-Registry}
BOT=${BOT:-github-actions}
owner=${REPO%%/*}
repo=${REPO#*/}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
HISTORY=${HISTORY:-$tmp/history.json}

fail() {
  echo "stats.sh: $*" >&2
  exit 1
}

gql() {
  req=$(jq -n --arg q "$2" --argjson v "$3" '{query: $q, variables: $v}')
  if [ "$1" = read ]; then
    out=$(printf '%s' "$req" | curl -fsS --retry 3 --retry-all-errors -H "Authorization: Bearer $GH_TOKEN" -H "Content-Type: application/json" -d @- https://api.github.com/graphql) || fail "GraphQL request failed"
  else
    out=$(printf '%s' "$req" | curl -fsS -H "Authorization: Bearer $GH_TOKEN" -H "Content-Type: application/json" -d @- https://api.github.com/graphql) || fail "GraphQL mutation failed"
  fi
  if ! printf '%s' "$out" | jq -e '(.errors | not) and (.data | type == "object")' > /dev/null 2>&1; then
    fail "$(printf '%s' "$out" | jq -c '.errors // .' 2>/dev/null || printf '%.300s' "$out")"
  fi
  printf '%s' "$out"
}

rest() {
  out=$(curl -fsS --retry 3 --retry-all-errors -H "Authorization: Bearer $GH_TOKEN" -H "Accept: application/vnd.github+json" "https://api.github.com$1") || fail "GET $1 failed"
  printf '%s' "$out" | jq -e 'type == "array"' > /dev/null 2>&1 || fail "GET $1 did not answer a list"
  printf '%s' "$out"
}

previous() {
  code=$(curl -sS --retry 3 -o "$tmp/previous" -w '%{http_code}' "https://raw.githubusercontent.com/$REPO/stats/$1") || code=000
  case $code in
    200) jq -c . "$tmp/previous" 2> /dev/null || { echo "stats.sh: $1 on the stats branch is not JSON, starting without it" >&2; echo '{}'; } ;;
    404) echo '{}' ;;
    *) fail "$1 on the stats branch answered $code" ;;
  esac
}

lower() {
  printf '%s' "$1" | tr '[:upper:]' '[:lower:]'
}

entries() {
  for p in sites/*.json rules/*.json plugins/*.json apps/*.json themes/*/ taggers/*/; do
    [ -e "$p" ] || continue
    p=${p%/}
    case $(basename "$p" .json) in
      *[!a-z0-9._-]*) echo "stats.sh: skipped $p, not a registry name" >&2; continue ;;
    esac
    file=$p
    if [ -d "$p" ]; then
      file=""
      for f in "$p/model.json" "$p/theme.json"; do [ -f "$f" ] && file=$f && break; done
    fi
    printf '%s/%s|%s|%s\n' "${p%%/*}" "$(basename "$p" .json)" "$file" "$p"
  done
}

field() {
  [ -n "$1" ] || return 0
  jq -r --arg f "$2" '.[$f] // empty | tostring' "$1" 2> /dev/null || echo "stats.sh: $1 is not JSON" >&2
}

ids=$(gql read 'query($o: String!, $r: String!) { repository(owner: $o, name: $r) { id discussionCategories(first: 50) { nodes { id name } } } }' \
  "$(jq -n --arg o "$owner" --arg r "$repo" '{o: $o, r: $r}')") || exit 1
repo_id=$(printf '%s' "$ids" | jq -r '.data.repository.id')
category_id=$(printf '%s' "$ids" | jq -r --arg c "$CATEGORY" '.data.repository.discussionCategories.nodes[] | select(.name == $c) | .id')
[ -n "$category_id" ] || fail "no discussion category named $CATEGORY"

discussions() {
  : > "$tmp/found"
  cursor=null
  while :; do
    page=$(gql read 'query($o: String!, $r: String!, $c: ID!, $after: String) { repository(owner: $o, name: $r) { discussions(first: 100, after: $after, categoryId: $c, orderBy: {field: CREATED_AT, direction: ASC}) { nodes { id number title url locked body author { login } reactionGroups { content reactors { totalCount } } } pageInfo { hasNextPage endCursor } } } }' \
      "$(jq -n --arg o "$owner" --arg r "$repo" --arg c "$category_id" --argjson a "$cursor" '{o: $o, r: $r, c: $c, after: $a}')") || exit 1
    printf '%s' "$page" | jq -c '.data.repository.discussions.nodes[]' >> "$tmp/found"
    [ "$(printf '%s' "$page" | jq -r '.data.repository.discussions.pageInfo.hasNextPage')" = true ] || break
    cursor=$(printf '%s' "$page" | jq '.data.repository.discussions.pageInfo.endCursor')
  done
  jq -s -c --arg b "$BOT" '[.[] | select(.author.login == $b or .author.login == $b + "[bot]")] | sort_by(.number)' "$tmp/found"
}

history() {
  known=$(previous history.json) || exit 1
  printf '%s' "$known" | jq '{format: 1, pulls: [.pulls[]? | select((.number | type) == "number" and (.files | type) == "array")]}' > "$HISTORY"
  : > "$tmp/new"
  page=1
  while :; do
    list=$(rest "/repos/$REPO/pulls?state=closed&sort=created&direction=asc&per_page=100&page=$page") || exit 1
    [ "$(printf '%s' "$list" | jq length)" -gt 0 ] || break
    printf '%s' "$list" | jq -c --slurpfile h "$HISTORY" \
      '.[] | select(.merged_at != null) | select(.number | IN($h[0].pulls[].number) | not) | {number, url: .html_url, author: (.user.login // "ghost"), merged_at}' >> "$tmp/new"
    page=$((page + 1))
  done
  while read -r pull; do
    n=$(printf '%s' "$pull" | jq .number)
    : > "$tmp/files"
    page=1
    while :; do
      list=$(rest "/repos/$REPO/pulls/$n/files?per_page=100&page=$page") || exit 1
      [ "$(printf '%s' "$list" | jq length)" -gt 0 ] || break
      printf '%s' "$list" | jq -c '.[] | {filename} + if .previous_filename then {previous_filename} else {} end' >> "$tmp/files"
      page=$((page + 1))
    done
    jq --argjson p "$pull" --slurpfile f "$tmp/files" '.pulls = (.pulls + [$p + {files: $f}] | sort_by(.number))' "$HISTORY" > "$tmp/history"
    mv "$tmp/history" "$HISTORY"
  done < "$tmp/new"
}

plan() {
  jq -n -c --slurpfile h "$HISTORY" --slurpfile e .github/history.json --rawfile list "$tmp/entries" '
    def entry: split("/") | if length > 1 then .[0:2] | join("/") else null end;
    def key: split("/") | .[0] + "/" + (.[1] | sub("\\.json$"; ""));
    ($h[0].pulls | sort_by(.merged_at, .number) | reverse) as $pulls
    | [$list | split("\n")[] | select(. != "") | split("|") | {key: .[0], path: .[2]}]
    | map(.key as $k
      | (reduce $pulls[] as $p ({paths: [.path], hits: [], from: []};
          .paths as $at
          | ([$p.files[] | select(.filename | entry | IN($at[])) | .previous_filename // empty | entry | select(. != null) | select(IN($at[]) | not)] | unique) as $new
          | if any($p.files[]; (.filename | entry | IN($at[])) or (.previous_filename // "" | entry | IN($at[]))) then .hits += [$p.number] else . end
          | .paths += $new
          | .from += ($new | map(key)))) as $r
      | ([$e[0] | to_entries[] | select(.key | IN($r.paths[] | key)) | .value[]] + $r.hits) as $ns
      | {key: $k, value: {from: $r.from, changes: ([$h[0].pulls[] | select(.number | IN($ns[]))] | sort_by(.merged_at, .number) | map("- \(.merged_at[:10]) [#\(.number)](\(.url)) by @\(.author)") | join("\n"))}})
    | from_entries'
}

body() {
  key=$1
  file=$2
  path=$3
  desc=$(field "$file" description | tr '\n' ' ' | sed 's/ *$//; s/#/#\&#8203;/g; s/@/@\&#8203;/g')
  by=$(field "$file" by | sed 's/#/#\&#8203;/g; s/@/@\&#8203;/g')
  [ "$(lower "$desc")" = "${key#*/}" ] && desc=""
  [ -n "$desc" ] && printf '%s\n\n' "$desc"
  [ -n "$by" ] && printf 'By %s · ' "$by"
  printf '[Its entry in the registry](https://github.com/%s/tree/main/%s)\n\n' "$REPO" "$path"
  list=$(jq -r --arg k "$key" '.[$k].changes' "$tmp/plan")
  [ -n "$list" ] && printf '**Changes**\n\n%s\n\n' "$list"
  printf 'Vote with 👍 or 👎 on this post. Comments are welcome.\n'
}

mutate() {
  answer=$(gql write "$1" "$2") || exit 1
  sleep 2
}

edit() {
  if answer=$(gql write "$1" "$2" 2> "$tmp/refused"); then
    sleep 2
    return 0
  fi
  grep -q '"FORBIDDEN"' "$tmp/refused" && return 1
  cat "$tmp/refused" >&2
  exit 1
}

comments() {
  cursor=null
  while :; do
    page=$(gql read 'query($id: ID!, $after: String) { node(id: $id) { ... on Discussion { comments(first: 100, after: $after) { nodes { body author { login } } pageInfo { hasNextPage endCursor } } } } }' \
      "$(jq -n --arg id "$1" --argjson a "$cursor" '{id: $id, after: $a}')") || exit 1
    printf '%s' "$page" | jq -r --arg b "$BOT" '.data.node.comments.nodes[] | select(.author.login == $b or .author.login == $b + "[bot]") | .body'
    [ "$(printf '%s' "$page" | jq -r '.data.node.comments.pageInfo.hasNextPage')" = true ] || break
    cursor=$(printf '%s' "$page" | jq '.data.node.comments.pageInfo.endCursor')
  done
}

unlisted() {
  jq -r -n --slurpfile p "$tmp/plan" --rawfile said "$tmp/said" --arg k "$1" \
    '$p[0][$k].changes | split("\n")[] | select(. != "") | select(capture("\\]\\((?<url>[^)]*)\\)").url as $u | $said | contains("](" + $u + ")") | not)'
}

changes() {
  id=$(printf '%s' "$1" | jq -r .id)
  printf '%s' "$1" | jq -r .body > "$tmp/said"
  unlisted "$2" > "$tmp/unlisted"
  [ -s "$tmp/unlisted" ] || return 0
  comments "$id" >> "$tmp/said"
  unlisted "$2" > "$tmp/unlisted"
  while read -r line; do
    mutate 'mutation($id: ID!, $b: String!) { addDiscussionComment(input: {discussionId: $id, body: $b}) { comment { url } } }' \
      "$(jq -n --arg id "$id" --arg b "**Changed** ${line#- }" '{id: $id, b: $b}')" || exit 1
    echo "$2: posted a change, $(printf '%s' "$answer" | jq -r '.data.addDiscussionComment.comment.url')"
  done < "$tmp/unlisted"
}

case "${1:-}" in
  open)
    have=$(discussions) || exit 1
    history
    entries > "$tmp/entries"
    plan > "$tmp/plan" || exit 1
    while IFS='|' read -r key file path; do
      text=$(body "$key" "$file" "$path") || exit 1
      d=$(printf '%s' "$have" | jq -c --arg t "$key" '[.[] | select(.title == $t)][0] // empty')
      [ -n "$d" ] || d=$(printf '%s' "$have" | jq -c --slurpfile p "$tmp/plan" --arg k "$key" \
        '. as $h | $p[0] as $p | [$p[$k].from[] | select(. as $f | $p | has($f) | not) | . as $f | first($h[] | select(.title == $f))] | first // empty')
      if [ -n "$d" ] && [ "$(printf '%s' "$d" | jq -r .title)" != "$key" ]; then
        id=$(printf '%s' "$d" | jq -r .id)
        if [ "$(printf '%s' "$d" | jq .locked)" = true ]; then
          mutate 'mutation($id: ID!) { unlockLockable(input: {lockableId: $id}) { clientMutationId } }' "$(jq -n --arg id "$id" '{id: $id}')" || exit 1
        fi
        if edit 'mutation($id: ID!, $t: String!, $b: String!) { updateDiscussion(input: {discussionId: $id, title: $t, body: $b}) { discussion { url } } }' \
          "$(jq -n --arg id "$id" --arg t "$key" --arg b "$text" '{id: $id, t: $t, b: $b}')"; then
          echo "renamed $(printf '%s' "$d" | jq -r .title) to $key, $(printf '%s' "$d" | jq -r .url)"
          have=$(printf '%s' "$have" | jq -c --arg id "$id" --arg t "$key" 'map(if .id == $id then .title = $t | .locked = false else . end)')
          continue
        fi
        echo "GitHub refused to rename $(printf '%s' "$d" | jq -r .url) to $key: a new discussion takes its place"
        have=$(printf '%s' "$have" | jq -c --arg id "$id" 'map(if .id == $id then .locked = false else . end)')
        d=""
      fi
      if [ -z "$d" ]; then
        mutate 'mutation($r: ID!, $c: ID!, $t: String!, $b: String!) { createDiscussion(input: {repositoryId: $r, categoryId: $c, title: $t, body: $b}) { discussion { url } } }' \
          "$(jq -n --arg r "$repo_id" --arg c "$category_id" --arg t "$key" --arg b "$text" '{r: $r, c: $c, t: $t, b: $b}')" || exit 1
        echo "opened $(printf '%s' "$answer" | jq -r '.data.createDiscussion.discussion.url')"
      else
        id=$(printf '%s' "$d" | jq -r .id)
        if [ "$(printf '%s' "$d" | jq .locked)" = true ]; then
          mutate 'mutation($id: ID!) { unlockLockable(input: {lockableId: $id}) { clientMutationId } }' "$(jq -n --arg id "$id" '{id: $id}')" || exit 1
          echo "unlocked $key, back in the registry"
        fi
        changes "$d" "$key"
      fi
    done < "$tmp/entries"
    printf '%s' "$have" | jq -r '[.[] | select(.title | test("^(sites|rules|themes|taggers|plugins|apps)/[a-z0-9._-]+$"))] | group_by(.title)[] | sort_by(.number) | .[0] as $k | .[1:][] | select(.locked | not) | .id + "|" + .url + "|" + $k.title + "|" + ($k.number | tostring)' > "$tmp/copies"
    while IFS='|' read -r id url title n; do
      mutate 'mutation($id: ID!, $b: String!) { addDiscussionComment(input: {discussionId: $id, body: $b}) { comment { url } } }' \
        "$(jq -n --arg id "$id" --arg b "The votes for $title are counted on #$n." '{id: $id, b: $b}')" || exit 1
      mutate 'mutation($id: ID!) { lockLockable(input: {lockableId: $id}) { clientMutationId } }' "$(jq -n --arg id "$id" '{id: $id}')" || exit 1
      echo "locked $url, a copy of $title"
    done < "$tmp/copies"
    keys=$(cut -d'|' -f1 "$tmp/entries" | jq -R -s 'split("\n") | map(select(. != ""))')
    printf '%s' "$have" | jq -r --argjson k "$keys" \
      '[.[] | select(.title | test("^(sites|rules|themes|taggers|plugins|apps)/[a-z0-9._-]+$"))] | group_by(.title)[] | sort_by(.number) | .[0] | select(.locked | not) | select(.title as $t | $k | index($t) | not) | .id + "|" + .title' > "$tmp/gone"
    while IFS='|' read -r id title; do
      mutate 'mutation($id: ID!) { lockLockable(input: {lockableId: $id}) { clientMutationId } }' "$(jq -n --arg id "$id" '{id: $id}')" || exit 1
      echo "locked $title, no longer in the registry"
    done < "$tmp/gone"
    ;;
  count)
    last=$(previous stats.json) || exit 1
    have=$(discussions) || exit 1
    echo '{}' > "$tmp/stars"
    votes='{}'
    entries > "$tmp/entries"
    while IFS='|' read -r key file path; do
      d=$(printf '%s' "$have" | jq -c --arg t "$key" '[.[] | select(.title == $t)][0] // empty')
      up=0
      down=0
      url=""
      if [ -n "$d" ]; then
        up=$(printf '%s' "$d" | jq '[.reactionGroups[] | select(.content == "THUMBS_UP") | .reactors.totalCount] | add // 0')
        down=$(printf '%s' "$d" | jq '[.reactionGroups[] | select(.content == "THUMBS_DOWN") | .reactors.totalCount] | add // 0')
        url=$(printf '%s' "$d" | jq -r '.url')
      fi
      stars=0
      src=$(field "$file" repo)
      [ -n "$src" ] || src=$(field "$file" source)
      gh=$(printf '%s' "$src" | sed -n 's|^https://\(www\.\)\{0,1\}github\.com/\([^/]*\)/\([^/#?]*\).*|\2/\3|p' | sed 's/\.git$//')
      if [ -n "$gh" ] && [ "$(lower "$gh")" != "$(lower "$REPO")" ]; then
        stars=$(jq -r --arg r "$(lower "$gh")" '.[$r] // empty' "$tmp/stars")
        if [ -z "$stars" ]; then
          code=$(curl -sSL --retry 3 -o "$tmp/repo" -w '%{http_code}' -H "Authorization: Bearer $GH_TOKEN" -H "Accept: application/vnd.github+json" "https://api.github.com/repos/$gh") || code=000
          case $code in
            200) stars=$(jq -e '.stargazers_count | numbers' "$tmp/repo" 2> /dev/null) || stars=kept ;;
            404) stars=0 ;;
            *) stars=kept ;;
          esac
          [ "$stars" = kept ] && echo "stats.sh: $gh answered $code, its stars stay at the last count" >&2
          jq --arg r "$(lower "$gh")" --arg n "$stars" '.[$r] = $n' "$tmp/stars" > "$tmp/stars.new" && mv "$tmp/stars.new" "$tmp/stars"
        fi
        [ "$stars" = kept ] && stars=$(printf '%s' "$last" | jq --arg k "$key" '.votes[$k].stars // 0')
      fi
      if [ -n "$url" ] || [ "$stars" != 0 ]; then
        votes=$(printf '%s' "$votes" | jq --arg k "$key" --argjson up "$up" --argjson down "$down" --argjson stars "$stars" --arg url "$url" \
          '.[$k] = ({up: $up, down: $down, stars: $stars} + (if $url == "" then {} else {url: $url} end))')
      fi
    done < "$tmp/entries"
    jq -n --argjson votes "$votes" --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" '{format: 1, at: $at, votes: $votes}'
    ;;
esac
