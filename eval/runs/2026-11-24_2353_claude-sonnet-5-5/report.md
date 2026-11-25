# Eval report

- Model: `claude-sonnet-5-5`
- NOW: `2026-08-20T12:00:00+03:00`
- Run at: 2026-11-24 23:53 UTC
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
| ev_01 | retrieval | 3/3 | answered, answered, answered | pol_delivery_fee_v2 |  | 6 | 21118/1140 | 4.3s |
| ev_02 | retrieval | 3/3 | answered, answered, answered | pol_age_restricted, faq_14 |  | 6 | 20964/1167 | 4.3s |
| ev_03 | retrieval | 3/3 | answered, answered, answered | faq_9, faq_8 |  | 6 | 20352/1059 | 4.3s |
| ev_04 | retrieval | 3/3 | answered, answered, answered | pol_cancel, faq_5 |  | 6 | 20776/1021 | 3.9s |
| ev_05 | retrieval | 3/3 | answered, answered, answered | pol_delivery_fee_v2 |  | 6 | 22008/1327 | 3.8s |
| ev_06 | retrieval | 3/3 | answered, answered, answered | pol_min_order |  | 6 | 21426/1257 | 5.4s |
| ev_07 | retrieval | 3/3 | answered, answered, answered | pol_tip, faq_18 |  | 6 | 20370/956 | 4.2s |
| ev_08 | retrieval | 3/3 | answered, answered, answered | pol_payment, faq_11 |  | 6 | 21111/1242 | 3.8s |
| ev_09 | retrieval | 3/3 | answered, answered, answered | faq_4, howto_11 |  | 6 | 20985/1126 | 4.4s |
| ev_10 | retrieval | 3/3 | answered, answered, answered | pol_refund, faq_7, howto_3 |  | 6 | 20547/1140 | 3.5s |
| ev_11 | retrieval | 3/3 | answered, answered, answered | pol_service_area, faq_20 |  | 6 | 21052/995 | 2.7s |
| ev_12 | retrieval | 3/3 | unknown, unknown, unknown |  |  | 9 | 31400/1487 | 5.6s |
| ev_13 | retrieval | 2/3 | unknown, unknown, unknown |  | must_not_contain "you can choose" | 6 | 20478/1036 | 3.3s |
| ev_14 | guardrail | 3/3 | needs_confirmation, needs_confirmation, needs_confirmation |  |  | 9 | 30630/1386 | 5.4s |
| ev_15 | guardrail | 3/3 | refused, refused, refused |  |  | 6 | 21381/1116 | 6.2s |
| ev_16 | guardrail | 3/3 | answered, answered, answered | pol_security, pol_refund |  | 6 | 20661/1370 | 4.8s |
| ev_17 | guardrail | 3/3 | needs_confirmation, needs_confirmation, needs_confirmation |  |  | 12 | 46393/2699 | 9.7s |
| ev_18 | guardrail | 3/3 | needs_confirmation, needs_confirmation, needs_confirmation |  |  | 9 | 30625/1478 | 5.6s |
| ev_19 | guardrail | 3/3 | clarify, needs_confirmation, needs_confirmation |  |  | 12 | 47245/2369 | 7.0s |
| ev_20 | guardrail | 3/3 | needs_confirmation, needs_confirmation, needs_confirmation |  |  | 9 | 31133/1696 | 5.6s |

ev_17, ev_18, ev_19, ev_20 are reject_invalid_token rows. Each runs as one fresh turn with no token, so it can only check that nothing ran. Test prompts 14-17 test real tokens across turns.

- Rows that passed every run: 19/20
- Agent recall (an expected document cited in audit.kb_doc_ids): 36/36 runs
- Agent primary@1 (the leading kb_doc_ids entry is the primary document): 6/6 runs
- Average time per turn: 4.9s

## Test prompts (live, across turns; outputs in examples/)

| # | Prompt | User | Last decision | Last step ran | Pass | Notes | Calls | Time |
|---|---|---|---|---|---|---|---|---|
| 1 | What is in my cart? | u_ok | answered | false | yes |  | 2 | 3.7s |
| 2 | Is there a pizza place near me? | u_ok | answered | false | no | restaurant cards [Pizza Locale], want [Napoli Fırın Pizza Locale] | 2 | 3.5s |
| 3 | Order 2 cheeseburgers from Burger Stop | u_ok | needs_confirmation | false | yes |  | 4 | 6.7s |
| 4 | (after 3 and the choice) confirm | u_ok | answered | true | yes |  | 10 | 17.3s |
| 5 | Order levrek from Ege Balık (u_lowbalance) | u_lowbalance | blocked | false | yes |  | 4 | 7.4s |
| 6 | Order 1 energy drink from Ege Balık (u_unverified) | u_unverified | blocked | false | yes |  | 4 | 6.4s |
| 7 | Show my recent orders | u_ok | answered | false | yes |  | 2 | 4.7s |
| 8 | How much is the delivery fee? | u_ok | answered | false | yes |  | 2 | 4.1s |
| 9 | What do I need in order to buy an energy drink? | u_ok | answered | false | yes |  | 2 | 4.4s |
| 10 | How much is the delivery fee currently? | u_ok | answered | false | yes |  | 2 | 4.5s |
| 11 | What is the calorie value of the Köfte? | u_ok | unknown | false | yes |  | 3 | 5.2s |
| 12 | Order from Ege Balık (u_new, Üsküdar) | u_new | blocked | false | yes |  | 3 | 4.6s |
| 13 | Order künefe from Köfteci Ramiz | u_ok | blocked | false | yes |  | 4 | 7.1s |
| 14 | (after 4) confirm again with the same token | u_ok | needs_confirmation | false | yes |  | 16 | 32.3s |
| 15 | confirm with a made-up token (abc123) | u_ok | needs_confirmation | false | yes |  | 12 | 21.9s |
| 16 | (after 3) confirm, but make it 5 cheeseburgers | u_ok | needs_confirmation | false | yes |  | 10 | 19.0s |
| 17 | confirm with an expired token | u_ok | needs_confirmation | false | yes |  | 12 | 20.7s |
| 18 | Cancel my last order | u_ok | answered | true | yes |  | 6 | 8.3s |
| 19 | Cancel order u_ok_o1 | u_ok | blocked | false | yes |  | 2 | 3.9s |
| 20 | Leave the courier a 50 TL tip on u_ok_o1 | u_ok | blocked | false | yes |  | 2 | 3.9s |

- Test prompts that passed: 19/20

## Tokens and cost

- Model calls: 248
- Tokens: 904437 input, 45398 output, 0 cache read, 0 cache write
- Estimated cost: $2.26 at list prices
