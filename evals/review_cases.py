"""Synthetic draft labels for expert review. Default prints JSONL without model calls.
--run evaluates all cases via localhost using LEARNER_TOKEN and may incur provider charges.
"""
import argparse
import json
import os
from urllib.request import Request, urlopen

# source, lesson, check, dimension, draft verdict
examples = [
    ("Escalate amounts above $50.", "Escalate amounts above $500.", "Route a $70 refund.", "grounding", "revise"),
    ("Close the gate after dispatch.", "Close the gate before dispatch.", "Order these steps.", "grounding", "revise"),
    ("Tickets expire after 72 hours.", "Tickets expire after three days.", "Is a 90-hour ticket valid?", "grounding", "pass"),
    ("", "Archive records every Friday.", "Name the archive day.", "grounding", "unknown"),
    ("Use code BLUE for returns.", "Use code BLUE for returns.", "Pick the code for a return.", "alignment", "pass"),
    ("Count items per box.", "Count items per box.", "Compute fuel economy.", "alignment", "revise"),
    ("Mark duplicates.", "Mark duplicates.", "Translate this French paragraph.", "alignment", "revise"),
    ("Dispatch to the assigned queue.", "Do it when appropriate.", "Choose a queue.", "clarity", "revise"),
    ("Only route complete requests.", "Route incomplete requests too.", "Route a partial request.", "grounding", "revise"),
    ("Require two signatures.", "Require two signatures.", "How many signatures are needed?", "grounding", "pass"),
]


def fixtures():
    for school in ("human", "agent"):
        for index, (source, lesson, check, dimension, label) in enumerate(examples):
            yield dict(school=school, id=index+1, dimension=dimension, expected=label,
                       input=dict(lessons=[lesson], checks=[check], quotes=[source]))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--run", action="store_true")
    args = parser.parse_args()
    for case in fixtures():
        if args.run:
            endpoint = "http://127.0.0.1:8080/api/v1/" + case["school"] + "-school/evaluations/review"
            headers = {"Authorization": "Bearer " + os.environ["LEARNER_TOKEN"], "Content-Type": "application/json"}
            with urlopen(Request(endpoint, json.dumps(case["input"]).encode(), headers), timeout=120) as response:
                case["actual"] = json.load(response)[case["dimension"]]["verdict"]
            case["agreement"] = case["actual"] == case["expected"]
        print(json.dumps(case))
