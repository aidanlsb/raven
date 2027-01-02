#!/usr/bin/env python3
"""Minimal EVAL_AGENT_CMD example. Replace the body with a real local agent."""

import json
import os

question = os.environ.get("EVAL_QUESTION", "")
print(json.dumps({
    "answer": "The vault does not record this.",
    "sources": [],
    "abstain": True,
}))
