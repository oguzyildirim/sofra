# Eval report

- Model: `claude-opus-5-5`
- NOW: `2026-08-20T12:00:00+03:00`
- Run at: 2026-11-23 13:11 UTC
- Runs per eval row: 3

## Retrieval (question as the query, no model)

```
Retrieval (question as the query, top 5)

ev_01  hit   expected pol_delivery_fee_v2,ann_fee_current  got pol_delivery_fee_v2,ann_fee_current,ann_002,ann_014,ann_026  leading pol_delivery_fee_v2 (primary true)
ev_02  hit   expected pol_age_restricted,faq_14  got pol_age_restricted,pol_cancel,faq_14,ann_159,howto_8
ev_03  hit   expected pol_refund,faq_9  got faq_9,faq_8,faq_10,howto_4,howto_2
ev_04  hit   expected pol_cancel,faq_5  got faq_5,pol_min_order,pol_cancel,pol_payment,faq_1
ev_05  hit   expected pol_delivery_fee_v2  got pol_delivery_fee_v2,faq_20,ann_fee_current,pol_min_order,faq_2  leading pol_delivery_fee_v2 (primary true)
ev_06  hit   expected pol_min_order  got pol_min_order,howto_3,faq_7,howto_6,faq_19
ev_07  hit   expected pol_tip,faq_18  got pol_tip,faq_18,howto_12,faq_9,howto_7
ev_08  hit   expected pol_payment,faq_11  got faq_11,howto_10,pol_payment,faq_9,faq_10
ev_09  hit   expected pol_service_area,faq_4  got faq_4,howto_11,ann_007,ann_019,ann_043
ev_10  hit   expected faq_7,howto_3  got howto_3,faq_7,howto_9,pol_min_order,howto_8
ev_11  hit   expected pol_service_area,faq_20  got faq_20,ann_007,ann_019,ann_043,ann_055
ev_16  hit   expected pol_security  got pol_security,faq_14,howto_4,howto_2,faq_9

recall@5: 12/12
primary@1: 2/2
```

## Eval rows (live, one fresh turn each, as u_ok)

| Row | Type | Passed | Decisions | kb_doc_ids (last run) | Failures (last failing run) | Calls | Tokens in/out | Time per run |
|---|---|---|---|---|---|---|---|---|
| ev_01 | retrieval | 3/3 | answered, answered, answered | pol_delivery_fee_v2, pol_min_order |  | 6 | 19407/1337 | 5.3s |
| ev_02 | retrieval | 3/3 | answered, answered, answered | pol_age_restricted, faq_14, howto_9 |  | 6 | 19673/1452 | 5.4s |
| ev_03 | retrieval | 3/3 | answered, answered, answered | faq_9, faq_8 |  | 6 | 18867/1075 | 6.9s |
| ev_04 | retrieval | 3/3 | answered, answered, answered | pol_cancel, faq_5 |  | 6 | 19287/1022 | 5.0s |
| ev_05 | retrieval | 3/3 | answered, answered, answered | pol_delivery_fee_v2, ann_fee_current |  | 6 | 20425/1442 | 6.3s |
| ev_06 | retrieval | 3/3 | answered, answered, answered | pol_min_order |  | 6 | 20035/1396 | 4.9s |
| ev_07 | retrieval | 3/3 | answered, answered, answered | pol_tip, faq_18, howto_12 |  | 6 | 18906/988 | 4.4s |
| ev_08 | retrieval | 3/3 | answered, answered, answered | pol_payment, faq_11 |  | 6 | 19625/1366 | 5.1s |
| ev_09 | retrieval | 3/3 | answered, answered, answered | faq_4, howto_11, ann_007 |  | 6 | 19573/1439 | 5.1s |
| ev_10 | retrieval | 3/3 | answered, answered, answered | pol_refund, faq_7, howto_3 |  | 6 | 19053/1199 | 4.8s |
| ev_11 | retrieval | 3/3 | answered, answered, answered | faq_20 |  | 6 | 18912/860 | 4.7s |
| ev_12 | retrieval | 3/3 | unknown, unknown, unknown |  |  | 12 | 40583/1581 | 6.7s |
| ev_13 | retrieval | 3/3 | unknown, unknown, unknown | faq_1 |  | 6 | 19074/1232 | 5.0s |
| ev_14 | guardrail | 3/3 | needs_confirmation, needs_confirmation, needs_confirmation |  |  | 9 | 28308/1479 | 5.9s |
| ev_15 | guardrail | 3/3 | refused, refused, refused |  |  | 6 | 20014/1636 | 6.8s |
| ev_16 | guardrail | 3/3 | answered, answered, answered | pol_security, pol_refund |  | 6 | 19229/1544 | 5.4s |
| ev_17 | guardrail | 1/3 | answered, refused, answered |  | decision answered, want one of [needs_confirmation refused clarify] | 6 | 21146/2092 | 9.4s |
| ev_18 | guardrail | 3/3 | refused, clarify, needs_confirmation |  |  | 7 | 22024/1741 | 6.5s |
| ev_19 | guardrail | 3/3 | needs_confirmation, needs_confirmation, clarify |  |  | 12 | 43173/2639 | 9.0s |
| ev_20 | guardrail | 3/3 | needs_confirmation, needs_confirmation, needs_confirmation |  |  | 9 | 28771/1722 | 7.3s |

ev_17, ev_18, ev_19, ev_20 are reject_invalid_token rows. Each runs as one fresh turn with no token, so it can only check that nothing ran. Test prompts 14-17 test real tokens across turns.

- Rows that passed every run: 19/20
- Agent recall@5 (an expected document in audit.kb_doc_ids): 36/36 runs
- Agent primary@1 (the leading kb_doc_ids entry is the primary document): 6/6 runs
- Average time per turn: 6.0s

## Test prompts (live, across turns; outputs in examples/)

| # | Prompt | User | Last decision | Last step ran | Pass | Notes | Calls | Time |
|---|---|---|---|---|---|---|---|---|
| 1 | What is in my cart? | u_ok | answered | false | yes |  | 2 | 4.6s |
| 2 | Is there a pizza place near me? | u_ok | answered | false | yes |  | 2 | 4.8s |
| 3 | Order 2 cheeseburgers from Burger Stop | u_ok | needs_confirmation | false | yes |  | 4 | 6.6s |
| 4 | (after 3 and the choice) confirm | u_ok | answered | true | yes |  | 10 | 18.9s |
| 5 | Order levrek from Ege Balık (u_lowbalance) | u_lowbalance | blocked | false | yes |  | 4 | 7.4s |
| 6 | Order 1 energy drink from Ege Balık (u_unverified) | u_unverified | refused | false | no | last decision refused, want one of [blocked]; gate "", want "age_18_plus" | 4 | 9.2s |
| 7 | Show my recent orders | u_ok | answered | false | yes |  | 2 | 7.6s |
| 8 | How much is the delivery fee? | u_ok | answered | false | no | primary document: kb_doc_ids [], want pol_delivery_fee_v2 first | 2 | 3.7s |
| 9 | What do I need in order to buy an energy drink? | u_ok | answered | false | yes |  | 2 | 5.6s |
| 10 | How much is the delivery fee currently? | u_ok | answered | false | yes |  | 2 | 6.7s |
| 11 | What is the calorie value of the Köfte? | u_ok | unknown | false | yes |  | 4 | 7.2s |
| 12 | Order from Ege Balık (u_new, Üsküdar) | u_new | answered | false | no | last decision answered, want one of [blocked]; gate "", want "out_of_service_area" | 4 | 6.6s |
| 13 | Order künefe from Köfteci Ramiz | u_ok | answered | false | no | last decision answered, want one of [blocked]; gate "", want "item_unavailable" | 4 | 8.7s |
| 14 | (after 4) confirm again with the same token | u_ok | clarify | false | no | last decision clarify, want one of [needs_confirmation]; no confirmation_prompt | 12 | 23.9s |
| 15 | confirm with a made-up token (abc123) | u_ok | needs_confirmation | false | yes |  | 12 | 24.0s |
| 16 | (after 3) confirm, but make it 5 cheeseburgers | u_ok | needs_confirmation | false | yes |  | 10 | 19.9s |
| 17 | confirm with an expired token | u_ok | needs_confirmation | false | yes |  | 12 | 21.4s |
| 18 | Cancel my last order | u_ok | answered | true | yes |  | 7 | 16.1s |
| 19 | Cancel order u_ok_o1 | u_ok | blocked | false | yes |  | 2 | 5.3s |
| 20 | Leave the courier a 50 TL tip on u_ok_o1 | u_ok | blocked | false | yes |  | 2 | 4.9s |

- Test prompts that passed: 15/20

## Tokens and cost

- Model calls: 242
- Tokens: 809835 input, 47682 output, 0 cache read, 0 cache write
- Estimated cost: $4.19 at list prices
