import hashlib
import unittest
from urllib.parse import quote
from import_hoith_photo_candidates import canonical_title, file_page


class ParserTest(unittest.TestCase):
    def test_filepath(self):
        self.assertEqual(canonical_title('http://commons.wikimedia.org/wiki/Special:FilePath/Moscow%20Manege.jpg'),
                         ('File:Moscow Manege.jpg','commons_filepath'))

    def test_direct_page_and_unicode_aliases(self):
        a = canonical_title('https://commons.wikimedia.org/wiki/File:%D0%9C%D0%B0%D0%BD%D0%B5%D0%B6_2024.jpg')
        b = canonical_title('http://commons.wikimedia.org/wiki/Special:FilePath/%D0%9C%D0%B0%D0%BD%D0%B5%D0%B6%202024.jpg')
        self.assertEqual(a[0], b[0])
        self.assertEqual(file_page(a[0]), 'https://commons.wikimedia.org/wiki/File:%D0%9C%D0%B0%D0%BD%D0%B5%D0%B6_2024.jpg')

    def test_direct_upload(self):
        title = 'Moscow_Manege_-_2024.jpg'
        h = hashlib.md5(title.encode(),usedforsecurity=False).hexdigest()[:2]
        base = 'http://upload.wikimedia.org/wikipedia/commons/'
        original = base+h[0]+'/'+h+'/'+title
        thumbnail = base+'thumb/'+h[0]+'/'+h+'/'+title+'/960px-'+title
        generic_thumbnail = base+'thumb/'+h[0]+'/'+h+'/'+title+'/300px-thumbnail.jpg'
        self.assertEqual(canonical_title(original), ('File:Moscow Manege - 2024.jpg','commons_upload_original'))
        self.assertEqual(canonical_title(thumbnail), ('File:Moscow Manege - 2024.jpg','commons_upload_thumbnail'))
        self.assertEqual(canonical_title(generic_thumbnail), ('File:Moscow Manege - 2024.jpg','commons_upload_thumbnail'))
        for bad in [original.replace('/'+h+'/','/00/'), thumbnail.replace('960px-', 'badpx-'), thumbnail.replace('960px-'+title,'960px-unrelated.jpg')]:
            with self.assertRaises(ValueError):
                canonical_title(bad)

    def test_fails_closed(self):
        base='https://commons.wikimedia.org/wiki/Special:FilePath/'
        for raw in [
            base+'House.svg', base+'File.pdf', base+'Bad%ZZ.jpg',
            base+'Invalid%FF.jpg',base+'Two.jpg;Other.jpg',base+'Two.jpg%3BOther.jpg',base+'foo/bar.jpg',
            base+'foo%2Fbar.jpg',base+'foo%252Fbar.jpg',base+'foo.jpg?width=500',base+'foo.jpg#x',
            base+'foo%00.jpg','https://commons.wikimedia.org/wiki/Category:House',
            'https://commons.wikimedia.org.evil.example/wiki/File:House.jpg',
            'https://other.example@commons.wikimedia.org/wiki/File:House.jpg',
            'https://commons.wikimedia.org:443/wiki/File:House.jpg',
            'https://upload.wikimedia.org/wikipedia/en/7/75/Foo.jpg',
        ]:
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                canonical_title(raw)

if __name__ == '__main__':
    unittest.main()
