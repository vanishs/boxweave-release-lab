import copy
import json
import unittest

from mcp_resource_probe import wire_result
from mcp_testkit import ProbeReport, ToolReply


class ResourceLinkWireTests(unittest.TestCase):
    def reply(self, links=()):
        body = {"text": "alpha\nbeta\ngamma\n", "tracking_id": "one"}
        content = [{"type": "text", "text": json.dumps(body)}, *links]
        return ToolReply("box_file_read", body, content,
                         {"structuredContent": body, "content": content})

    def test_inline_and_opt_in(self):
        uri = "boxweave://boxes/test/file"
        link = {"type": "resource_link", "name": "lines.txt", "uri": uri, "size": 17}
        r = ProbeReport("wire")
        self.assertEqual(wire_result(r, "inline", self.reply()),
                         wire_result(r, "opt-in", self.reply([link]), uri))
        self.assertEqual(r.as_dict()["failed"], 0)

    def test_reject_unrequested_missing_and_wrong_link(self):
        uri = "boxweave://boxes/test/file"
        link = {"type": "resource_link", "name": "lines.txt", "uri": uri, "size": 17}
        for reply, expected in [(self.reply([link]), None), (self.reply(), uri),
                                (self.reply([dict(link, uri="other")]), uri),
                                (self.reply([dict(link, size=True)]), uri)]:
            with self.subTest(expected=expected):
                with self.assertRaises(AssertionError):
                    wire_result(ProbeReport("wire"), "check", reply, expected)

    def test_reject_legacy_only_and_legacy_mismatch(self):
        for mode in ("missing", "mismatch"):
            reply = copy.deepcopy(self.reply())
            if mode == "missing":
                del reply.raw["structuredContent"]
            else:
                reply.raw["content"][0]["text"] = "{}"
            with self.assertRaises(AssertionError):
                wire_result(ProbeReport("wire"), "check", reply)
