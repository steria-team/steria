import unittest
from address_match import historical_address,osm_address,house_key,distinctive

def osm(street,number):return osm_address({'tags':{'addr:street':street,'addr:housenumber':number}})
class AddressTests(unittest.TestCase):
    def test_equivalent(self):
        fixtures=[
         ('улица Плющиха, дом 9, строение 4','Плющиха улица','9с4'),
         ('Шубинский переулок, дом 6, строение 4','Шубинский пер.','6 стр. 4'),
         ('2-й Вражский переулок, дом 1, корпус 1','2-й Вражский переулок','1к1'),
         ('Малая Пироговская улица, дом 9/6','улица Малая Пироговская','9/6'),
         ('1-й Смоленский переулок, дом 17А','1-й Смоленский переулок','17A'),
         ('поселение Рязановское, деревня Алхимово, Полевая улица, дом 39, строение 1','Полевая улица','39с1'),
        ]
        for addr,street,num in fixtures:
            with self.subTest(addr=addr):self.assertEqual(historical_address(addr),osm(street,num));self.assertIsNotNone(historical_address(addr))
    def test_different_numbers_and_buildings(self):
        self.assertNotEqual(historical_address('улица Плющиха, дом 9, строение 4'),osm('улица Плющиха','9с3'))
        self.assertNotEqual(historical_address('улица Плющиха, дом 9, строение 4'),osm('улица Плющиха','9к4'))
        self.assertNotEqual(historical_address('улица Плющиха, дом 9, строение 4'),osm('улица Плющиха','9'))
        self.assertNotEqual(historical_address('улица Плющиха, дом 9'),osm('улица Плющева','9'))
    def test_missing_or_ambiguous(self):
        self.assertIsNone(historical_address('123'))
        self.assertIsNone(historical_address('2-й Вражский переулок'))
        self.assertIsNone(historical_address('улица Плющиха, дом 9, квартира 2'))
        self.assertIsNone(osm_address({'tags':{'addr:housenumber':'9'}}))
        self.assertEqual(distinctive('Многоквартирный жилой дом'),'')
        self.assertEqual(distinctive('Административно-офисное здание'),'')
        self.assertTrue(distinctive('Дом культуры имени Горького'))
if __name__=='__main__':unittest.main()
