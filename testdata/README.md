# Fixtures

`benign.diff` is a synthetic version-only update.

`validator-reconstruction.diff` is a **report-backed minimal reconstruction**,
not an authenticated historical patch. The original openconnect-sso commit
9d107786fa851c6305dadb3573aab5330a041524 was removed. The function skeleton,
exact path expression, mode and patch formatting are reconstructed.

Reported facts: a bundled validator binary was added and run using sudo during
packaging; a contemporary issue identifies the build phase. Researchers linked
its second stage to an infostealer/RAT/SSH worm. No binary payload is included.

Sources:
- https://lists.archlinux.org/archives/list/aur-general@lists.archlinux.org/message/PMATLG676MPBWUJPZZ75WJ4H3BKE7TVL/
- https://github.com/lenucksi/aur-malware-check/issues/52
- https://gist.github.com/ysf/502a324ff301d0c738e8ae011272fd59
- https://gist.github.com/ysf/57850cdee152da066ac51c07a452e883

Unit tests use fake API decisions; they test contracts, not model accuracy.
Never execute fixture code. A larger independently labeled corpus is needed
to measure false positives and false negatives.
