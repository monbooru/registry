#!/bin/sh
set -eu

CATEGORY=${CATEGORY:-Registry}
owner=${REPO%%/*}
repo=${REPO#*/}

gql() {
  out=$(jq -n --arg q "$1" --argjson v "$2" '{query: $q, variables: $v}' \
    | curl -fsS --retry 3 --retry-all-errors -H "Authorization: Bearer $GH_TOKEN" -H "Content-Type: application/json" -d @- https://api.github.com/graphql)
  if printf '%s' "$out" | jq -e '.errors' > /dev/null; then
    echo "stats.sh: $(printf '%s' "$out" | jq -c '.errors')" >&2
    exit 1
  fi
  printf '%s' "$out"
}

rest() {
  curl -fsS --retry 3 --retry-all-errors -H "Authorization: Bearer $GH_TOKEN" -H "Accept: application/vnd.github+json" "https://api.github.com$1"
}

entries() {
  for p in sites/*.json rules/*.json plugins/*.json apps/*.json themes/*/ taggers/*/; do
    [ -e "$p" ] || continue
    p=${p%/}
    file=$p
    if [ -d "$p" ]; then
      file=""
      for f in "$p/model.json" "$p/theme.json"; do [ -f "$f" ] && file=$f && break; done
    fi
    printf '%s/%s\t%s\t%s\n' "${p%%/*}" "$(basename "$p" .json)" "$file" "$p"
  done
}

ids=$(gql 'query($o: String!, $r: String!) { repository(owner: $o, name: $r) { id discussionCategories(first: 50) { nodes { id name } } } }' \
  "$(jq -n --arg o "$owner" --arg r "$repo" '{o: $o, r: $r}')")
repo_id=$(printf '%s' "$ids" | jq -r '.data.repository.id')
category_id=$(printf '%s' "$ids" | jq -r --arg c "$CATEGORY" '.data.repository.discussionCategories.nodes[] | select(.name == $c) | .id')
[ -n "$category_id" ] || { echo "stats.sh: no discussion category named $CATEGORY" >&2; exit 1; }

discussions() {
  all='[]'
  cursor=null
  while :; do
    page=$(gql 'query($o: String!, $r: String!, $c: ID!, $after: String) { repository(owner: $o, name: $r) { discussions(first: 100, after: $after, categoryId: $c) { nodes { id title url locked body reactionGroups { content reactors { totalCount } } } pageInfo { hasNextPage endCursor } } } }' \
      "$(jq -n --arg o "$owner" --arg r "$repo" --arg c "$category_id" --argjson a "$cursor" '{o: $o, r: $r, c: $c, after: $a}')")
    all=$(printf '%s' "$all" | jq --argjson p "$page" '. + $p.data.repository.discussions.nodes')
    [ "$(printf '%s' "$page" | jq -r '.data.repository.discussions.pageInfo.hasNextPage')" = true ] || break
    cursor=$(printf '%s' "$page" | jq '.data.repository.discussions.pageInfo.endCursor')
  done
  printf '%s' "$all"
}

changes() {
  name=$1
  path=$2
  found='[]'
  for sha in $(rest "/repos/$REPO/commits?sha=main&per_page=100&path=$path" | jq -r '.[].sha'); do
    found=$(printf '%s' "$found" | jq --argjson p "$(rest "/repos/$REPO/commits/$sha/pulls")" \
      '. + [$p[] | select(.merged_at != null) | {n: .number, url: .html_url, by: .user.login, at: .merged_at[:10]}]')
  done
  if [ "$found" = '[]' ]; then
    found=$(printf '%s' "$merged" | jq --arg n "$name" \
      '[.[] | select(.title | ascii_downcase | test("\\badd\\b.*\\b" + ($n | ascii_downcase) + "\\b"))][-1:]')
  fi
  printf '%s' "$found" | jq -r 'unique_by(.n) | sort_by(.at, .n) | .[] | "- \(.at) [#\(.n)](\(.url)) by @\(.by)"'
}

body() {
  key=$1
  file=$2
  path=$3
  desc=""
  by=""
  if [ -n "$file" ]; then
    desc=$(jq -r '.description // empty' "$file" 2>/dev/null | tr '\n' ' ' | sed 's/ *$//; s/@/@\&#8203;/g')
    by=$(jq -r '.by // empty' "$file" 2>/dev/null | sed 's/@/@\&#8203;/g')
  fi
  [ "$(printf '%s' "$desc" | tr '[:upper:]' '[:lower:]')" = "${key#*/}" ] && desc=""
  [ -n "$desc" ] && printf '%s\n\n' "$desc"
  [ -n "$by" ] && printf 'By %s · ' "$by"
  printf '[Its entry in the registry](https://github.com/%s/tree/main/%s)\n\n' "$REPO" "$path"
  list=$(changes "${key#*/}" "$path")
  [ -n "$list" ] && printf '**Changes**\n\n%s\n\n' "$list"
  printf 'Vote with 👍 or 👎 on this post. Comments are welcome.\n'
}

case "${1:-}" in
  open)
    have=$(discussions)
    merged=$(for page in 1 2 3 4 5; do rest "/repos/$REPO/pulls?state=closed&per_page=100&page=$page"; done \
      | jq -s '[.[][] | select(.merged_at != null) | {n: .number, url: .html_url, by: .user.login, at: .merged_at[:10], title}]')
    entries | while IFS="$(printf '\t')" read -r key file path; do
      text=$(body "$key" "$file" "$path")
      d=$(printf '%s' "$have" | jq -c --arg t "$key" '[.[] | select(.title == $t)][0] // empty')
      if [ -z "$d" ]; then
        gql 'mutation($r: ID!, $c: ID!, $t: String!, $b: String!) { createDiscussion(input: {repositoryId: $r, categoryId: $c, title: $t, body: $b}) { discussion { url } } }' \
          "$(jq -n --arg r "$repo_id" --arg c "$category_id" --arg t "$key" --arg b "$text" '{r: $r, c: $c, t: $t, b: $b}')" \
          | jq -r '"opened " + .data.createDiscussion.discussion.url'
        sleep 2
      elif printf '%s' "$d" | jq -e --arg b "$text" '(.locked | not) and ((.body | gsub("\r"; "") | rtrimstr("\n")) != ($b | rtrimstr("\n")))' > /dev/null; then
        gql 'mutation($id: ID!, $b: String!) { updateDiscussion(input: {discussionId: $id, body: $b}) { discussion { url } } }' \
          "$(jq -n --arg id "$(printf '%s' "$d" | jq -r .id)" --arg b "$text" '{id: $id, b: $b}')" \
          | jq -r '"updated " + .data.updateDiscussion.discussion.url'
        sleep 2
      fi
    done
    keys=$(entries | cut -f1 | jq -R -s 'split("\n") | map(select(. != ""))')
    printf '%s' "$have" | jq -r --argjson k "$keys" \
      '.[] | select(.locked | not) | select(.title | test("^(sites|rules|themes|taggers|plugins|apps)/[a-z0-9._-]+$")) | select(.title as $t | $k | index($t) | not) | .id + "\t" + .title' \
      | while IFS="$(printf '\t')" read -r id title; do
        gql 'mutation($id: ID!) { lockLockable(input: {lockableId: $id}) { clientMutationId } }' "$(jq -n --arg id "$id" '{id: $id}')" > /dev/null
        echo "locked $title, no longer in the registry"
      done
    ;;
  count)
    have=$(discussions)
    cache=$(mktemp)
    echo '{}' > "$cache"
    votes='{}'
    entries > "$cache.entries"
    while IFS="$(printf '\t')" read -r key file path; do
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
      src=""
      [ -n "$file" ] && src=$(jq -r '.repo // .source // empty' "$file" 2>/dev/null || true)
      gh=$(printf '%s' "$src" | sed -n 's|^https://github\.com/\([^/]*\)/\([^/#?]*\).*|\1/\2|p' | sed 's/\.git$//')
      if [ -n "$gh" ] && [ "$gh" != "$REPO" ]; then
        stars=$(jq -r --arg r "$gh" '.[$r] // empty' "$cache")
        if [ -z "$stars" ]; then
          code=$(curl -sS --retry 3 --retry-all-errors -o "$cache.repo" -w '%{http_code}' -H "Authorization: Bearer $GH_TOKEN" -H "Accept: application/vnd.github+json" "https://api.github.com/repos/$gh")
          case "$code" in
            200) stars=$(jq -r '.stargazers_count // 0' "$cache.repo") ;;
            404) stars=0 ;;
            *) echo "stats.sh: $gh answered $code" >&2; exit 1 ;;
          esac
          jq --arg r "$gh" --argjson n "$stars" '.[$r] = $n' "$cache" > "$cache.new" && mv "$cache.new" "$cache"
        fi
      fi
      if [ -n "$url" ] || [ "$stars" != 0 ]; then
        votes=$(printf '%s' "$votes" | jq --arg k "$key" --argjson up "$up" --argjson down "$down" --argjson stars "$stars" --arg url "$url" \
          '.[$k] = ({up: $up, down: $down, stars: $stars} + (if $url == "" then {} else {url: $url} end))')
      fi
    done < "$cache.entries"
    rm -f "$cache" "$cache.repo" "$cache.entries"
    jq -n --argjson votes "$votes" --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" '{format: 1, at: $at, votes: $votes}'
    ;;
  *)
    echo "usage: stats.sh open|count" >&2
    exit 2
    ;;
esac
