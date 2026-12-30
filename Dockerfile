FROM python:3.7.7-alpine

RUN adduser -D steria

WORKDIR /home/app

COPY requirements.txt requirements.txt

RUN pip install -r requirements.txt && pip install gunicorn

#install gunicorn

COPY steriaserver steriaserver

COPY steria.py .

ENV FLASK_APP steria.py

RUN chown -R steria:steria ./

USER steria

#EXPOSE 5000
CMD exec gunicorn --preload --workers 1 --threads 4 \
    --bind 0.0.0.0:${PORT:-5000} steria:app
