# Provider endpoint curl smoke test

**Mode** Live OpenAI adapter. **Model** `gpt-4o-mini`.

Curl exercised the real local Go HTTP router. An isolated in-memory connection store and a simulated learner session replaced production Redis and Supabase. The learner profile and lesson were seeded. The PUT request used the local OpenAI key. The samples use placeholders for the API key, bearer token, and `BASE_URL`. The isolated test server was shut down after the run.

## Anonymous status is rejected

```bash
curl -sS -X GET "$BASE_URL/ai/provider"
```

**HTTP 401**

```json
{
  "code": "SIGN_IN_REQUIRED",
  "error": "Sign in again",
  "message": "Sign in again",
  "success": false
}

```

## Initial connection status

```bash
curl -sS -X GET "$BASE_URL/ai/provider" \
  -H 'Authorization: Bearer <SIMULATED_LEARNER_TOKEN>'
```

**HTTP 200**

```json
{
  "status": "disconnected"
}

```

## Connect and verify the new key

```bash
curl -sS -X PUT "$BASE_URL/ai/provider" \
  -H 'Authorization: Bearer <SIMULATED_LEARNER_TOKEN>' \
  -H 'Content-Type: application/json' --data-binary @- <<'JSON'
{"apiKey":"<REDACTED_API_KEY>","provider":"openai"}
JSON
```

**HTTP 200**

```json
{
  "connectionVersion": "84fdce01-c0ba-4649-adf7-e1a166d22b87",
  "model": "gpt-4o-mini",
  "provider": "openai",
  "status": "connected",
  "verifiedAt": "2026-12-09T22:49:25.414077Z"
}

```

## Connection status after verification

```bash
curl -sS -X GET "$BASE_URL/ai/provider" \
  -H 'Authorization: Bearer <SIMULATED_LEARNER_TOKEN>'
```

**HTTP 200**

```json
{
  "connectionVersion": "84fdce01-c0ba-4649-adf7-e1a166d22b87",
  "model": "gpt-4o-mini",
  "provider": "openai",
  "status": "connected",
  "verifiedAt": "2026-12-09T22:49:25.414077Z"
}

```

## Generate a personalized explanation

```bash
curl -sS -X POST "$BASE_URL/professor/v2/explain" \
  -H 'Authorization: Bearer <SIMULATED_LEARNER_TOKEN>' \
  -H 'Content-Type: application/json' --data-binary @- <<'JSON'
{"agentId":"professor","concept":"Keep an equation balanced","difficulty":"easy","conceptContext":{"objective":"Solve a one-step equation","learnerAttempt":"I subtracted 3 from the left side only in x + 3 = 8."}}
JSON
```

**HTTP 200**

```json
{
  "success": true,
  "data": {
    "explanation": "To keep an equation balanced, you need to perform the same operation on both sides of the equation. In your example, x + 3 = 8, if you subtract 3 from the left side, you must also subtract 3 from the right side. This ensures that both sides remain equal. Instead of just subtracting 3 on the left, you should write it as: x + 3 - 3 = 8 - 3. This simplifies to x = 5. Can you see why it’s important to do the same operation on both sides?"
  },
  "metadata": {
    "tokensUsed": 114,
    "processingTime": 3.488491973,
    "cacheHit": false
  }
}

```

## Disconnect the provider

```bash
curl -sS -X DELETE "$BASE_URL/ai/provider" \
  -H 'Authorization: Bearer <SIMULATED_LEARNER_TOKEN>'
```

**HTTP 200**

```json
{
  "status": "disconnected"
}

```

## Read the same saved explanation after disconnect

```bash
curl -sS -X POST "$BASE_URL/professor/v2/explain" \
  -H 'Authorization: Bearer <SIMULATED_LEARNER_TOKEN>' \
  -H 'Content-Type: application/json' --data-binary @- <<'JSON'
{"agentId":"professor","concept":"Keep an equation balanced","difficulty":"easy","conceptContext":{"objective":"Solve a one-step equation","learnerAttempt":"I subtracted 3 from the left side only in x + 3 = 8."}}
JSON
```

**HTTP 200**

```json
{
  "success": true,
  "data": {
    "explanation": "To keep an equation balanced, you need to perform the same operation on both sides of the equation. In your example, x + 3 = 8, if you subtract 3 from the left side, you must also subtract 3 from the right side. This ensures that both sides remain equal. Instead of just subtracting 3 on the left, you should write it as: x + 3 - 3 = 8 - 3. This simplifies to x = 5. Can you see why it’s important to do the same operation on both sides?"
  },
  "metadata": {
    "tokensUsed": 114,
    "processingTime": 0.000136055,
    "cacheHit": true
  }
}

```

## New generation requires a connection

```bash
curl -sS -X POST "$BASE_URL/professor/v2/explain" \
  -H 'Authorization: Bearer <SIMULATED_LEARNER_TOKEN>' \
  -H 'Content-Type: application/json' --data-binary @- <<'JSON'
{"agentId":"professor","concept":"A new lesson on fractions","difficulty":"easy"}
JSON
```

**HTTP 412**

```json
{
  "code": "PROVIDER_REQUIRED",
  "error": "Connect an AI provider",
  "message": "Connect an AI provider",
  "success": false
}

```

## Result

Connection returned HTTP 200. The seeded explanation returned HTTP 200. After disconnect, repeating the same request returned the cached explanation, while a new request returned HTTP 412 with `PROVIDER_REQUIRED`.
