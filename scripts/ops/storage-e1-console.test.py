#!/usr/bin/env python3
import unittest

from storage_e1_console import result_frame


class ConsoleFrameTests(unittest.TestCase):
    def test_command_echo_is_not_the_operation_result(self):
        echo = "root@guest:# printf '\\nBEGIN\\n'; command; rc=$?; printf '\\nEND:%s\\n' \"$rc\"\r\n"
        self.assertIsNone(result_frame(echo, 'BEGIN', 'END'))
        self.assertEqual(result_frame(echo + '\r\nBEGIN\r\nactual-result\r\nEND:0\r\n', 'BEGIN', 'END'), (0, 'actual-result'))

    def test_incomplete_or_foreign_frame_is_not_promoted(self):
        for raw in ['BEGIN\npartial\n', 'OTHER\ndata\nEND:0\n', 'BEGIN\ndata\nEND:x\n']:
            with self.subTest(raw=raw):
                self.assertIsNone(result_frame(raw, 'BEGIN', 'END'))

    def test_explicit_failure_remains_a_failure(self):
        self.assertEqual(result_frame('BEGIN\nidentity-mismatch\nEND:1\n', 'BEGIN', 'END'), (1, 'identity-mismatch'))


if __name__ == '__main__':
    unittest.main()
