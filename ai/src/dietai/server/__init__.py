"""gRPC 外殼：只做 proto 與 domain 模型之間的轉換。"""

import os

# OpenCV 解碼時的像素上限。OpenCV 只在 import cv2 時讀這個環境變數，所以在 gRPC 外殼
# 載入時（``python -m dietai.server`` 先載入本套件，再載入用到 cv2 的模組）設定；
# 值與 ``devtools.images.MAX_DECODE_PIXELS`` 相同（測試會檢查）。PNG／JPEG 另在解碼前讀標頭檢查。
OPENCV_MAX_IMAGE_PIXELS = 100_000_000
os.environ.setdefault("OPENCV_IO_MAX_IMAGE_PIXELS", str(OPENCV_MAX_IMAGE_PIXELS))
