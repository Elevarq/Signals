#!/usr/bin/env bash
# G4DR-R012. Bare "collect" prints help and exits zero. The API accepts a
# request asynchronously, so verify the actual completion for each target.
jkl_trigger() {
  sc collect now --force | jq -er '
    select(.status == "collection triggered") | .request_id |
    select(type == "string" and length > 0)'
}

# Empty expected ID means this target is offline. R009 separately requires
# that its re-exported history has the previous snapshot ID.
jkl_completed() {
  jq -se --arg req "$1" --arg target "$2" --arg sid "$3" '
    map(select(.audit_event == "collection_completed" and
               .request_id == $req and .target == $target)) |
    length == 1 and (.[0] |
      if $sid == "" then .status == "failed" and .collectors_success == 0
      else .status == "success" and .snapshot_id == $sid and
           .collectors_success > 0 and .collectors_failed == 0
      end)' >/dev/null
}
