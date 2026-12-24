"""Send one exception through the official sentry-sdk client to crowsnest.

Required environment:
  CROWSNEST_SENTRY_DSN   example http://<publicKey>@127.0.0.1:8080/<dsnProjectId>
  CROWSNEST_MARKER       unique exception message for this run
"""

import os
import sys

import sentry_sdk

DSN = os.environ.get("CROWSNEST_SENTRY_DSN", "").strip()
MARKER = os.environ.get("CROWSNEST_MARKER", "").strip()

if not DSN or not MARKER:
    sys.stderr.write("CROWSNEST_SENTRY_DSN and CROWSNEST_MARKER are required\n")
    sys.exit(2)

sentry_sdk.init(
    dsn=DSN,
    traces_sample_rate=0.0,
    auto_session_tracking=False,
    # sentry-sdk 3.x replaced send_default_pii with structured data_collection.
    data_collection={"user_info": False, "http_bodies": []},
)

try:
    raise ValueError(MARKER)
except ValueError:
    sentry_sdk.capture_exception()

# flush() returns None on older sentry-sdk releases and a bool on newer ones;
# only an explicit False means the transport did not drain in time.
if sentry_sdk.flush(timeout=15) is False:
    sys.stderr.write("python sender: transport did not flush within the timeout\n")
    sys.exit(1)

print({"ok": True, "sdk": "sentry-sdk", "marker": MARKER})
