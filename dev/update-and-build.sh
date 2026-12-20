# Shared by the "Run Dev Build" scripts: choose a branch (main unless you pick another),
# get its latest code from GitHub, and build it.
# Written for the bash that comes with macOS (3.2), so no newer bash features.
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:$PATH"
pause() { read -r -p "Press Return to close this window."; }

echo "Checking GitHub for branches..."
if ! git fetch --prune --quiet origin; then
  echo
  echo "Couldn't reach GitHub. Check the internet connection and try again."
  pause; return 1
fi

# main first, then other branches, newest first (Dependabot's update branches left out).
branches=("main")
while IFS= read -r b; do
  case "$b" in main|HEAD|dependabot/*) ;; *) branches+=("$b") ;; esac
done < <(git for-each-ref --sort=-committerdate --format='%(refname:lstrip=3)' refs/remotes/origin)

choice=main
if [ "${#branches[@]}" -gt 1 ]; then
  echo
  echo "Which version do you want to build?"
  i=1
  for b in "${branches[@]}"; do
    info=$(git log -1 --format='%<(60,trunc)%s (%cr)' "origin/$b" 2>/dev/null | sed -E 's/ +(\([^()]*\))$/ \1/')
    if [ "$i" = 1 ]; then
      printf "  %d) %s  [default]\n      %s\n" "$i" "$b" "$info"
    else
      printf "  %d) %s\n      %s\n" "$i" "$b" "$info"
    fi
    i=$((i + 1))
  done
  while true; do
    read -r -p "Type a number, or press Return for main: " n
    if [ -z "$n" ]; then choice=main; break; fi
    case "$n" in
      *[!0-9]*) ;;
      *) if [ "$n" -ge 1 ] && [ "$n" -le "${#branches[@]}" ]; then choice="${branches[$((n - 1))]}"; break; fi ;;
    esac
    echo "Please type a number from 1 to ${#branches[@]}, or just press Return."
  done
fi

echo
echo "Getting the latest $choice..."
if [ "$(git rev-parse --abbrev-ref HEAD)" != "$choice" ]; then
  if ! git switch --quiet "$choice" 2>/dev/null && ! git switch --quiet --track "origin/$choice"; then
    echo
    echo "Couldn't switch to $choice. If you changed files in this folder, run 'git status' to see them."
    pause; return 1
  fi
fi
if ! git merge --ff-only --quiet "origin/$choice"; then
  echo
  echo "Couldn't update. If you changed files in this folder, run 'git status' to see them."
  pause; return 1
fi
if ! command -v go >/dev/null; then
  echo
  echo "Go isn't installed. Install it with:  brew install go"
  pause; return 1
fi
echo "Building..."
if ! go build -ldflags "-X github.com/dlfarl2/dvr-viewer/dvr.Version=$(cat VERSION)-dev.local" -o dvrviewer-dev .; then
  echo; echo "Build failed (details above)."
  pause; return 1
fi
git log -1 --format="Running $choice, version %h: %s (%cr)"
echo
