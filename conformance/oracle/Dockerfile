# HarfBuzz as the reference of the conformance tests.
FROM python:3.13-slim
RUN pip install --no-cache-dir uharfbuzz==0.57.0
COPY oracle.py /oracle.py
CMD ["python3", "-u", "/oracle.py"]
