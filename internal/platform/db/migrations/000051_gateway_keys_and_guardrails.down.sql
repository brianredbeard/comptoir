-- Reverse migration 000051: drop gateway_keys and guardrails tables

DROP TABLE IF EXISTS guardrails;
DROP TABLE IF EXISTS gateway_keys;
