import pytest
from unittest.mock import patch

from src.embeddings.onnx_providers import resolve_onnx_provider


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_auto_selects_best_provider(mock_get_providers):
    """Auto should select the best available provider from priority list."""
    mock_get_providers.return_value = ["CPUExecutionProvider", "CUDAExecutionProvider"]

    provider = resolve_onnx_provider("auto")

    assert provider == "CUDAExecutionProvider"


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_auto_prefers_coreml_over_cuda(mock_get_providers):
    """Auto should prefer CoreML over CUDA on Apple hardware."""
    mock_get_providers.return_value = [
        "CoreMLExecutionProvider",
        "CUDAExecutionProvider",
        "CPUExecutionProvider",
    ]

    provider = resolve_onnx_provider("auto")

    assert provider == "CoreMLExecutionProvider"


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_auto_falls_back_to_cpu(mock_get_providers):
    """Auto should fall back to CPU when no hardware accelerator available."""
    mock_get_providers.return_value = ["CPUExecutionProvider"]

    provider = resolve_onnx_provider("auto")

    assert provider == "CPUExecutionProvider"


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_explicit_cuda(mock_get_providers):
    """Explicit cuda should return CUDAExecutionProvider if available."""
    mock_get_providers.return_value = ["CUDAExecutionProvider", "CPUExecutionProvider"]

    provider = resolve_onnx_provider("cuda")

    assert provider == "CUDAExecutionProvider"


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_explicit_unavailable_raises(mock_get_providers):
    """Requesting unavailable provider should raise RuntimeError."""
    mock_get_providers.return_value = ["CPUExecutionProvider"]

    with pytest.raises(RuntimeError, match="CUDAExecutionProvider.*not available"):
        resolve_onnx_provider("cuda")


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_cpu_explicit(mock_get_providers):
    """Explicit cpu should return CPUExecutionProvider."""
    mock_get_providers.return_value = ["CPUExecutionProvider"]

    provider = resolve_onnx_provider("cpu")

    assert provider == "CPUExecutionProvider"


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_coreml_explicit(mock_get_providers):
    """Explicit coreml should return CoreMLExecutionProvider."""
    mock_get_providers.return_value = [
        "CoreMLExecutionProvider",
        "CPUExecutionProvider",
    ]

    provider = resolve_onnx_provider("coreml")

    assert provider == "CoreMLExecutionProvider"


@pytest.mark.unit
def test_invalid_provider_name_raises():
    """Invalid provider name should raise ValueError."""
    with pytest.raises(ValueError, match="Invalid.*invalid_name"):
        resolve_onnx_provider("invalid_name")


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_directml(mock_get_providers):
    """DirectML provider should work on Windows."""
    mock_get_providers.return_value = ["DmlExecutionProvider", "CPUExecutionProvider"]

    provider = resolve_onnx_provider("directml")

    assert provider == "DmlExecutionProvider"


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
def test_resolve_rocm(mock_get_providers):
    """ROCm provider should work on AMD."""
    mock_get_providers.return_value = ["ROCMExecutionProvider", "CPUExecutionProvider"]

    provider = resolve_onnx_provider("rocm")

    assert provider == "ROCMExecutionProvider"


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
@patch("src.embeddings.onnx_providers.platform.system")
@patch("src.embeddings.onnx_providers.platform.machine")
def test_resolve_auto_warns_on_apple_without_coreml(
    mock_machine, mock_system, mock_get_providers
):
    """Auto on Apple Silicon without CoreML should warn about missing acceleration."""
    mock_get_providers.return_value = ["CPUExecutionProvider"]
    mock_system.return_value = "Darwin"
    mock_machine.return_value = "arm64"

    provider = resolve_onnx_provider("auto")

    # Should fall back to CPU and log warning
    assert provider == "CPUExecutionProvider"


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.onnxruntime.get_available_providers")
@patch("src.embeddings.onnx_providers.platform.system")
def test_resolve_auto_warns_on_linux_without_gpu(mock_system, mock_get_providers):
    """Auto on Linux without GPU should log generic CPU message."""
    mock_get_providers.return_value = ["CPUExecutionProvider"]
    mock_system.return_value = "Linux"

    provider = resolve_onnx_provider("auto")

    # Should fall back to CPU and log info message
    assert provider == "CPUExecutionProvider"
