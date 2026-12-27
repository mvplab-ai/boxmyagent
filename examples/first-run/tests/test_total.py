"""The second test deliberately exposes a missing shipping charge."""
import unittest


def total(prices, shipping):
    return sum(prices)


class CartTests(unittest.TestCase):
    def test_free_shipping(self):
        self.assertEqual(total([5, 7], shipping=0), 12)

    def test_shipping(self):
        self.assertEqual(total([5, 7], shipping=3), 15)
