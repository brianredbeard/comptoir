"""ONNX Runtime execution provider resolution for hardware abstraction."""

import platform

import onnxruntime
import structlog

logger = structlog.get_logger()

# Map user-facing names to ONNX Runtime execution provider strings
PROVIDER_MAP = {
    "cpu": "CPUExecutionProvider",
    "cuda": "CUDAExecutionProvider",
    "coreml": "CoreMLExecutionProvider",
    "directml": "DmlExecutionProvider",
    "rocm": "ROCMExecutionProvider",
}

# Priority order for auto-detection (best to worst)
AUTO_PRIORITY = [
    "CoreMLExecutionProvider",  # Apple hardware
    "CUDAExecutionProvider",  # NVIDIA GPU
    "ROCMExecutionProvider",  # AMD GPU
    "DmlExecutionProvider",  # DirectML (Windows)
    "CPUExecutionProvider",  # Universal fallback
]


def resolve_onnx_provider(provider: str) -> str:
    """Resolve user config to ONNX Runtime execution provider name.

    Args:
        provider: User config value (auto|cpu|cuda|coreml|directml|rocm)

    Returns:
        ONNX Runtime execution provider string (e.g., "CUDAExecutionProvider")

    Raises:
        ValueError: If provider name is invalid
        RuntimeError: If explicit provider requested but not available
    """
    if provider == "auto":
        return _resolve_auto()

    if provider not in PROVIDER_MAP:
        raise ValueError(
            f"Invalid ONNX provider '{provider}'. "
            f"Valid options: auto, cpu, cuda, coreml, directml, rocm"
        )

    # Explicit provider requested
    target = PROVIDER_MAP[provider]
    available = onnxruntime.get_available_providers()

    if target not in available:
        raise RuntimeError(
            f"{target} not available. "
            f"Available providers: {', '.join(available)}. "
            f"Install the appropriate package: "
            f"onnxruntime-gpu (NVIDIA), onnxruntime-silicon (Apple), or onnxruntime-rocm (AMD)."
        )

    logger.info("onnx_provider_selected", provider=target, mode="explicit")
    return target


def _resolve_auto() -> str:
    """Auto-detect best available ONNX execution provider."""
    available = onnxruntime.get_available_providers()

    for preferred in AUTO_PRIORITY:
        if preferred in available:
            logger.info("onnx_provider_selected", provider=preferred, mode="auto")

            # Warn if only CPU is available on GPU-capable hardware
            if preferred == "CPUExecutionProvider":
                _warn_missing_hardware_acceleration()

            return preferred

    # Fallback (should never happen - CPU is always available)
    logger.warning(
        "no_onnx_providers_available", falling_back_to="CPUExecutionProvider"
    )
    return "CPUExecutionProvider"


def _warn_missing_hardware_acceleration():
    """Log warning if GPU/accelerator appears available but ONNX provider isn't."""
    system = platform.system()
    machine = platform.machine()

    # Check for Apple Silicon
    if system == "Darwin" and machine == "arm64":
        logger.warning(
            "cpu_only_on_apple_silicon",
            msg="Only CPU provider available. For hardware acceleration, install: pip install onnxruntime-silicon",
        )
        return

    # Check for NVIDIA (heuristic - can't reliably detect without nvidia-smi)
    # Just log a generic message for non-Apple systems
    logger.info(
        "cpu_only_provider",
        msg="Using CPU. For GPU acceleration: pip install onnxruntime-gpu (NVIDIA) or onnxruntime-rocm (AMD)",
    )
