// llama_testhooks.go — the *ForTest seams other packages and the
// package tests use to observe launch/exit behavior without reaching
// into internals. Split verbatim from llama.go (same package, zero API
// changes).

package llm

func (s *LlamaServer) HasVulkanBackendForTest() bool {
	return s.hasVulkanBackend(s.src.Load())
}

func (s *LlamaServer) AutoGPUOffloadForTest() bool {
	return s.autoGPUOffload(s.src.Load())
}

func (s *LlamaServer) BuildArgsForTest(
	modelPath string,
	level int,
) []string {
	return s.buildArgs(s.src.Load(), modelPath, level)
}

func (s *LlamaServer) SetProjectorForTest(path string) {
	s.mu.Lock()
	s.mmproj = path
	s.mu.Unlock()
}

func (s *LlamaServer) ProjectorPathForTest() string {
	return s.ProjectorPath()
}

func MakeExitFailureForTest(
	err error,
	tail []string,
) error {
	return &exitFailure{
		err:  explainExit(err),
		tail: tail,
	}
}

func IsExitFailureForTest(err error) bool {
	_, ok := err.(*exitFailure)
	return ok
}

func NeedsNewerEngineForTest(err error) bool {
	return needsNewerEngine(err)
}

func CompactLinesForTest(
	lines []string,
	n int,
) string {
	return compactLines(lines, n)
}

// adoptExisting moved to adoption.go (v1.3.6): adoption now REQUIRES
// process-identity proof (listening PID + executable path equal to the
// managed engine binary) instead of trusting any /health 200 on the
// port.
