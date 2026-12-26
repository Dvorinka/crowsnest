// Pinned PostHog capture wire fixtures. The lz64 payload was produced with
// lz-string 1.4.x compressToBase64(JSON.stringify(payload)), matching the
// compression=lz64 body posthog-js sends.
export const posthogLz64Event = 'sdk_contract_posthog_lz64'

export const posthogLz64JSON =
  '{"event":"sdk_contract_posthog_lz64","properties":{"contract":"posthog-lz64","distinct_id":"sdk-contract-lz64"}}'

export const posthogLz64Capture =
  'N4IgpgbmB2AuIC4QGcAmBrA+gYwPZwCcBDbWTAB12VgAtcBzTAGwC8A2AFhABoRyDc5MAVgBLMMkSg8hEvCSVqdegFpWnHiFSjqo6KUyjUiFBhUzYxUmvZcAvnaA'
