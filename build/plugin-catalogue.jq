# Rebuilding a tag replaces its hashes without removing other releases.
def add_release($id; $release):
  .plugins[$id] |= ((. // []) | map(select(.version != $release.version)) + [$release]);
