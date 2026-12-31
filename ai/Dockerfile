FROM python:3.12-slim
WORKDIR /app
# OpenCV 與 pyzbar 需要的系統函式庫（libzbar0 為 pyzbar 執行期必需）
RUN apt-get update && apt-get install -y --no-install-recommends libgl1 libglib2.0-0 libzbar0 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -r -u 10001 -m appuser
COPY pyproject.toml ./
COPY src ./src
RUN pip install --no-cache-dir ".[vision,llm,grpc,db]"
USER appuser
EXPOSE 50051
ENV AI_GRPC_LISTEN=0.0.0.0:50051
CMD ["python", "-m", "dietai.server"]
