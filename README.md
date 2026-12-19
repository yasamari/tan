<img src="assets/icon.svg" width="64" height="64" alt="">

# tan

Self-hosted anime image library.

## Authentication

When `TAN_ENABLE_API=true` (default), `TAN_PASSWORD_HASH` must be set to a bcrypt hash:

```bash
nix run .#hash-password
# or:
mkpasswd -m bcrypt -R 12 -s
```

Created in [T3 Code](https://t3.codes).
