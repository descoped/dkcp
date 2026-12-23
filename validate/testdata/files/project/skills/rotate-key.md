# Rotate the signing key

1. Generate a new key with `parcel keys new`.
2. Sign the manifest with the old key and the new key.
3. Publish the new key id.
4. Remove the old key after one release.
