import unittest
from unittest.mock import patch

import profiles


class Profiles(unittest.TestCase):
    def test_rank_is_national_and_does_not_sum_the_top_tens(self):
        def row(n):
            return {"modelTotal": n, "models": {"top": []}}
        places = {"BR": row(19), "AC": row(19), "1": row(11), "2": row(8)}
        places["1"]["models"]["top"] = [{"name": "VW/GOL 1.0", "count": 5}]
        rows = [
            ["AC", "1", "VW/GOL 1.0", "2021", "5.00"],
            ["AC", "1", "VW/GOL 1.6", "2020", "6.00"],
            ["AC", "2", "VW/GOL 1.6", "2022", "7.00"],
            ["AC", "2", "VW/GOL 1.0", "Sem Informação", "1.00"],
            ["Sem Informação", "Sem Informação", "VW/GOL 1.0", "2021", "8.00"],
        ]
        meta = {"assigned": 19, "rows": 5, "unassignedByLabel": {"Sem Informação": 8}, "month": "2026-10"}
        def place(uf, town):
            return ("AC" if uf == "AC" else None, town)
        with patch("profiles.location", side_effect=place):
            result = profiles.aggregate(rows, places, meta)
            self.assertEqual(list(result), ["VW/GOL 1.0"])
            self.assertEqual(result["VW/GOL 1.0"]["years"], {"2021": 5, "?": 1})
            self.assertEqual(result["VW/GOL 1.0"]["rank"], 2)
            self.assertEqual(result["VW/GOL 1.0"]["states"], {"AC": 6})
            self.assertEqual(result["VW/GOL 1.0"]["cities"], [["1", 5], ["2", 1]])
            places["1"]["models"]["top"][0]["count"] += 1
            with self.assertRaises(ValueError):
                profiles.aggregate(rows, places, meta)
