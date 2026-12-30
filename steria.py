import os

from steriaserver import app
from steriaserver.houselib import get_index

# База загружается при старте, чтобы первый запрос не ждал её разбора.
get_index()

if __name__ == '__main__':
    port = int(os.environ.get('PORT', 5000))
    debug = os.environ.get('FLASK_DEBUG') == '1'
    app.run(debug=debug, host='0.0.0.0', port=port)
