#!/bin/sh
set -eu

auth() {
  if [ -n "${GH_TOKEN:-}" ]; then printf 'Authorization: Bearer %s' "$GH_TOKEN"; else printf 'X-No-Token: 1'; fi
}

api() {
  curl -fsS --retry 3 --retry-all-errors -H "$(auth)" -H "Accept: application/vnd.github+json" "https://api.github.com$1"
}

oldest_commit() {
  last=$(curl -fsSI --retry 3 --retry-all-errors -H "$(auth)" "https://api.github.com/repos/$REPO/commits?sha=main&per_page=1&path=$1" \
    | tr -d '\r' | sed -n 's/^[Ll]ink:.*[?&]page=\([0-9]*\)>; rel="last".*/\1/p')
  api "/repos/$REPO/commits?sha=main&per_page=1&page=${last:-1}&path=$1" | jq -r '.[0].sha // empty'
}

stars_of() {
  repo=$(printf '%s' "$1" | sed -n 's|^https://github\.com/\([^/]*\)/\([^/#?]*\).*|\1/\2|p' | sed 's/\.git$//')
  [ -n "$repo" ] && [ "$repo" != "$REPO" ] || { echo 0; return; }
  cached=$(jq -r --arg r "$repo" '.[$r] // empty' "$cache")
  if [ -z "$cached" ]; then
    code=$(curl -sS --retry 3 --retry-all-errors -o "$cache.repo" -w '%{http_code}' -H "$(auth)" -H "Accept: application/vnd.github+json" "https://api.github.com/repos/$repo")
    case "$code" in
      200) cached=$(jq -r '.stargazers_count // 0' "$cache.repo") ;;
      404) cached=0 ;;
      *) echo "stats.sh: $repo answered $code" >&2; exit 1 ;;
    esac
    jq --arg r "$repo" --argjson n "$cached" '.[$r] = $n' "$cache" > "$cache.new" && mv "$cache.new" "$cache"
  fi
  echo "$cached"
}

cache=$(mktemp)
echo '{}' > "$cache"
merged=$(for page in 1 2 3 4 5; do api "/repos/$REPO/pulls?state=closed&per_page=100&page=$page"; done \
  | jq -s '[.[][] | select(.merged_at != null) | {number, title}]')
votes='{}'
for p in sites/*.json rules/*.json plugins/*.json apps/*.json themes/*/ taggers/*/; do
  [ -e "$p" ] || continue
  p=${p%/}
  kind=${p%%/*}
  name=$(basename "$p" .json)
  file=$p
  if [ -d "$p" ]; then
    file=""
    for f in "$p/model.json" "$p/theme.json"; do [ -f "$f" ] && file=$f && break; done
  fi
  up=0
  url=""
  sha=$(oldest_commit "$p")
  if [ -n "$sha" ]; then
    pr=$(api "/repos/$REPO/commits/$sha/pulls" | jq -r '[.[] | select(.merged_at != null)][0].number // empty')
    if [ -n "$pr" ]; then
      issue=$(api "/repos/$REPO/issues/$pr")
      up=$(printf '%s' "$issue" | jq -r '.reactions["+1"] // 0')
      url=$(printf '%s' "$issue" | jq -r '.html_url')
    fi
  fi
  if [ -z "$url" ]; then
    pr=$(printf '%s' "$merged" | jq -r --arg n "$name" '[.[] | select(.title | ascii_downcase | test("^add\\b.*\\b" + ($n | ascii_downcase) + "\\b"))][-1].number // empty')
    if [ -n "$pr" ]; then
      issue=$(api "/repos/$REPO/issues/$pr")
      up=$(printf '%s' "$issue" | jq -r '.reactions["+1"] // 0')
      url=$(printf '%s' "$issue" | jq -r '.html_url')
    fi
  fi
  src=""
  [ -n "$file" ] && src=$(jq -r '.repo // .source // empty' "$file" 2>/dev/null || true)
  stars=0
  [ -n "$src" ] && stars=$(stars_of "$src")
  if [ "$up" != 0 ] || [ "$stars" != 0 ] || [ -n "$url" ]; then
    votes=$(printf '%s' "$votes" | jq --arg k "$kind/$name" --argjson up "$up" --argjson stars "$stars" --arg url "$url" \
      '.[$k] = ({up: $up, stars: $stars} + (if $url == "" then {} else {url: $url} end))')
  fi
done
rm -f "$cache" "$cache.repo"
jq -n --argjson votes "$votes" --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" '{format: 1, at: $at, votes: $votes}'
