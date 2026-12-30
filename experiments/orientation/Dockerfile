FROM python:3.12-slim
WORKDIR /cpu
COPY requirements.txt .
RUN pip install --no-cache-dir --only-binary=:all: -r requirements.txt
COPY worker.py deskew.py ./
RUN python worker.py /models
COPY serve.py ./
USER 65534
CMD ["python", "-B", "serve.py"]
