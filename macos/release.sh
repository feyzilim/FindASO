#!/bin/bash
# Loaded only on explicit release builds. There is deliberately no publish step.
fail() { echo "$*" >&2; exit 1; }
prepare_release() {
  tag=$1
  version=${tag#v}
  suffix=$version
  profile=FindASO
  bundle=app.openaso.desktop
  identity=${FINDASO_SIGN_ID:-}
  notary=${FINDASO_NOTARY_PROFILE:-}
  [[ -n $repo && -n $notary && $identity == "Developer ID Application: "* ]] || fail "Missing repository, Developer ID or notary profile"
  for cmd in git gh gitleaks docker; do command -v "$cmd" >/dev/null || fail "Missing $cmd"; done
  [[ -z $(git status --porcelain) ]] || fail "Dirty checkout"
  commit=$(git rev-parse HEAD)
  [[ $(git rev-parse "$tag^{commit}") == "$commit" && ${FINDASO_REVIEWED_COMMIT:-} == "$commit" ]] || fail "Review and tag must match HEAD"
  [[ $(gh api "repos/$repo/commits/$tag" --jq .sha) == "$commit" ]] || fail "Remote tag mismatch"
  [[ ${FINDASO_SONOMA_TESTED_COMMIT:-} == "$commit" ]] || fail "Sonoma validation required for this commit"
  [[ ${FINDASO_RIGHTS_REVIEWED_COMMIT:-} == "$commit" ]] || fail "License and reference data review required"
  security find-identity -v -p codesigning | grep -F "\"$identity\"" >/dev/null || fail "Signing identity missing"
  sign=(--force --options runtime --timestamp --sign "$identity")
  mkdir "$work/source"
  git archive "$commit" | tar -xf - -C "$work/source"
  if git ls-tree -r --name-only "$commit" | grep -Ei '(^|/)(backups|reports|dist|\.macos-cache|\.claude|\.env.*|node_modules)(/|$)|\.(key|p8|pem|p12|dump|mobileprovision|log|dmg)$'; then fail "Unexpected source material"; fi
  gitleaks git --redact --no-banner .
  gitleaks dir --redact --no-banner "$work/source"
  saved="$out/$version"
  mkdir -p "$saved"
  file="FindASO-$version-macOS-arm64.dmg"
  if [[ -e $saved/$file ]]; then
    [[ $(cat "$saved/commit") == "$commit" && $(cat "$saved/repo") == "$repo" ]] || fail "Existing release is from a different source"
    finish_release
    exit 0
  fi
}

publish_draft() {
  gitleaks dir --redact --no-banner "$app"
  codesign "${sign[@]}" "$disk"
  echo "$commit" >"$saved/commit"
  echo "$repo" >"$saved/repo"
  shasum -a 256 "$disk" | cut -d' ' -f1 >"$saved/unstapled"
  mv "$disk" "$saved/$file"
  finish_release
}

finish_release() {
  cd "$saved"
  codesign --verify --strict "$file"
  if [[ ! -f $file.sha256 ]]; then
    if ! xcrun stapler validate "$file" >/dev/null 2>&1; then
      verify "$(cat unstapled)" "$file"
      if [[ ! -s submitted.json ]]; then
        xcrun notarytool submit "$file" --keychain-profile "$notary" --output-format json >submission.tmp
        mv submission.tmp submitted.json
      fi
      submission=$(plutil -extract id raw submitted.json)
      echo "Notarization $submission"
      xcrun notarytool wait "$submission" --keychain-profile "$notary" --timeout 30m --output-format json >wait.json
      [[ $(plutil -extract status raw wait.json) == Accepted ]] || fail "Notarization not accepted"
      xcrun stapler staple "$file"
    fi
    xcrun stapler validate "$file"
    spctl --assess --type open --context context:primary-signature -v "$file"
    mkdir -p "$work/gatekeeper"
    hdiutil attach -readonly -nobrowse -quiet -mountpoint "$work/gatekeeper" "$file"
    mounted="$work/gatekeeper"
    spctl --assess --type execute -v "$mounted/FindASO.app"
    codesign --verify --deep --strict "$mounted/FindASO.app"
    hdiutil detach -quiet "$mounted"
    mounted=""
    shasum -a 256 "$file" >"$file.sha256"
  fi
  shasum -a 256 -c "$file.sha256"
  xcrun stapler validate "$file"
  checksum=$(cut -d' ' -f1 "$file.sha256")
  remote=$(gh release list -R "$repo" --limit 1000 --json tagName,isDraft --jq ".[] | select(.tagName==\"$tag\") | .isDraft")
  if [[ -z $remote ]]; then
    gh release create "$tag" --repo "$repo" --verify-tag --draft --title "FindASO $version" \
      --generate-notes --notes "Apple Silicon, macOS 14+. Quit FindASO and replace the application in Applications. Keep Application Support and Keychain intact. Local backups share the same disk. Manual updates only. SHA-256 $checksum"
  elif [[ $remote != true ]]; then fail "Release is already public"; fi
  gh release view "$tag" -R "$repo" --json assets,isDraft >draft.json
  python3 - "$file" "$checksum" <<'PY'
import json,sys
draft=json.load(open("draft.json"))
if not draft["isDraft"]: raise SystemExit("Already published")
for asset in draft["assets"]:
    if asset["name"]!=sys.argv[1] or asset.get("digest")!="sha256:"+sys.argv[2]:
        raise SystemExit("Verify existing draft manually")
PY
  if [[ $(gh release view "$tag" -R "$repo" --json assets --jq '.assets|length') == 0 ]]; then
    gh release upload "$tag" "$file" -R "$repo"
  fi
  [[ $(gh release view "$tag" -R "$repo" --json assets,isDraft --jq 'select(.isDraft) | .assets[0].digest') == "sha256:$checksum" ]] || fail "Remote checksum or draft status differs"
  echo "Draft verified. Manual publication only."
}
