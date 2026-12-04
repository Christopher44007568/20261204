#!/usr/bin/env bash
set -euo pipefail

B="${BASE:-http://127.0.0.1:8091}"
api() { curl -s -H "Content-Type: application/json" "$@"; }

echo "== 1. open sandbox and issue a short-lived token =="
SBX=$(api -X POST "$B/api/sandboxes")
SID=$(jq -r .id <<<"$SBX"); IID=$(jq -r .instanceId <<<"$SBX")
TOK=$(api -X POST "$B/api/tokens" -d "{\"sandboxId\":\"$SID\",\"capabilities\":[\"file:pick\",\"download\",\"toast\"]}")
TID=$(jq -r .id <<<"$TOK")
echo "sandbox=$SID instance=$IID token=$TID"

echo "== 2. grant file:pick, deny download (deny must not affect grants) =="
R1=$(api -X POST "$B/api/permissions/requests" -d "{\"tokenId\":\"$TID\",\"capability\":\"file:pick\",\"reason\":\"import\"}")
REQ1=$(jq -r .id <<<"$R1")
R2=$(api -X POST "$B/api/permissions/requests" -d "{\"tokenId\":\"$TID\",\"capability\":\"download\",\"reason\":\"export\"}")
REQ2=$(jq -r .id <<<"$R2")
api -X POST "$B/api/permissions/requests/$REQ1/grant" | jq -c '{id,status,resourceId}'
api -X POST "$B/api/permissions/requests/$REQ2/deny" -d '{"reason":"user declined"}' | jq -c '{id,status}'
api "$B/api/permissions/grants?instanceId=$IID" | jq -c .

echo "== 3. capability not in token -> 403 =="
curl -s -o /tmp/scope.json -w "status=%{http_code} " -X POST "$B/api/permissions/requests" \
  -d "{\"tokenId\":\"$TID\",\"capability\":\"camera\"}"; cat /tmp/scope.json; echo

echo "== 4. pending request expires, then expired token is rejected =="
R3=$(api -X POST "$B/api/permissions/requests" -d "{\"tokenId\":\"$TID\",\"capability\":\"toast\"}")
REQ3=$(jq -r .id <<<"$R3")
api -X POST "$B/api/permissions/requests/expire" -d "{\"tokenId\":\"$TID\"}" | jq -c .
curl -s -o /tmp/exp.json -w "expired-submit status=%{http_code} " -X POST "$B/api/permissions/requests" \
  -d "{\"tokenId\":\"$TID\",\"capability\":\"toast\"}"; cat /tmp/exp.json; echo
api "$B/api/permissions/requests/$REQ3" | jq -c '{id,status}'

echo "== 5. rebuild -> new identity, old token rejected, new token works =="
NEW=$(api -X POST "$B/api/sandboxes/$SID/rebuild")
NSID=$(jq -r .id <<<"$NEW"); NIID=$(jq -r .instanceId <<<"$NEW")
echo "new sandbox=$NSID new instance=$NIID"
[ "$NSID" != "$SID" ] && [ "$NIID" != "$IID" ] && echo "identity changed: OK"
curl -s -o /tmp/old.json -w "old-token status=%{http_code} " -X POST "$B/api/permissions/requests" \
  -d "{\"tokenId\":\"$TID\",\"capability\":\"toast\"}"; cat /tmp/old.json; echo
NTOK=$(api -X POST "$B/api/tokens" -d "{\"sandboxId\":\"$NSID\",\"capabilities\":[\"toast\"]}")
NTID=$(jq -r .id <<<"$NTOK")
api -X POST "$B/api/permissions/requests" -d "{\"tokenId\":\"$NTID\",\"capability\":\"toast\"}" | jq -c '{id,status}'

echo "== 6. close new sandbox -> pending invalidated + resources released =="
FTOK=$(api -X POST "$B/api/tokens" -d "{\"sandboxId\":\"$NSID\",\"capabilities\":[\"file:pick\"]}")
FTID=$(jq -r .id <<<"$FTOK")
R4=$(api -X POST "$B/api/permissions/requests" -d "{\"tokenId\":\"$FTID\",\"capability\":\"file:pick\"}")
REQ4=$(jq -r .id <<<"$R4")
api -X POST "$B/api/permissions/requests/$REQ4/grant" | jq -c '{id,status,resourceId}'
R5=$(api -X POST "$B/api/permissions/requests" -d "{\"tokenId\":\"$NTID\",\"capability\":\"toast\"}")
REQ5=$(jq -r .id <<<"$R5")
api -X POST "$B/api/sandboxes/$NSID/close" >/dev/null
api "$B/api/permissions/requests/$REQ4" | jq -c '{id,status}'
api "$B/api/permissions/requests/$REQ5" | jq -c '{id,status}'
api "$B/api/sandboxes/$NSID" | jq -c '{id,state,resourceCount:(.resources|length),released:[.resources[].released]}'

echo "== 7. embed group: independent run identity + two-view version sync =="
RUN1=$(api -X POST "$B/api/embed-group/runs" -d '{"state":{"label":"round 1"}}')
RUN2=$(api -X POST "$B/api/embed-group/runs" -d '{"state":{"label":"round 2"}}')
RID1=$(jq -r .id <<<"$RUN1"); RID2=$(jq -r .id <<<"$RUN2")
[ "$RID1" != "$RID2" ] && echo "distinct run ids: OK"
api -X POST "$B/api/embed-group/runs/$RID2/state" -d '{"phase":"updated"}' >/dev/null
VA=$(api "$B/api/embed-group/views"); VB=$(api "$B/api/embed-group/views")
echo "viewA version=$(jq -r .version <<<"$VA")  viewB version=$(jq -r .version <<<"$VB")"

echo "== 8. error candidate preserves original request identity =="
api -X POST "$B/api/embed-group/runs/$RID2/candidates" \
  -d '{"requestId":"req_42","capability":"download","code":"E_IO","message":"write failed"}' | jq -c '{id,requestId,code}'

echo "== 9. draft ownership: non-owner 403, owner continues =="
DRAFT=$(api -X POST "$B/api/embed-group/drafts" -d '{"ownerId":"owner_7","label":"g","payload":"base"}')
DID=$(jq -r .id <<<"$DRAFT")
curl -s -o /tmp/own.json -w "non-owner status=%{http_code} " -X POST "$B/api/embed-group/drafts/$DID/continue" \
  -d '{"actorId":"intruder_9","payload":"x"}'; cat /tmp/own.json; echo
api -X POST "$B/api/embed-group/drafts/$DID/continue" -d '{"actorId":"owner_7","payload":"more"}' | jq -c '{id,ownerId,continued,payload}'

echo "== 10. history contains expired and invalidated entries =="
api "$B/api/permissions/history" | jq -r 'group_by(.status)[] | "\(.[0].status): \(length)"'
echo "SMOKE-OK"
