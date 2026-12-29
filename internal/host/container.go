package host

import (
	"errors"
	"os"

	"github.com/ribotic/plugin-sdk/manifest"
)

// The container images set imageVariable to their name, cli or cli-dev. Outside of them
// it is not set, and nothing here applies.
const (
	imageVariable = "RIBOTIC_IMAGE"
	trustVariable = "RIBOTIC_ALLOW_TRUST"
	// imageCLI is the image for production, where only who starts it decides about keys.
	imageCLI = "cli"
)

var (
	errUpdate = errors.New("'ribotic update' is not supported in a container: ribotic is a part of the image; take a newer version of the image instead")
	errTrust  = errors.New("'ribotic plugin trust' and 'untrust' are not supported in this container image; " +
		"start it with '-e " + trustVariable + "=1' to allow them, or use the image cli-dev")
)

// container reads what the image, and who started it, say.
func (h *Host) container() {
	h.Image = os.Getenv(imageVariable)
	h.AllowTrust = os.Getenv(trustVariable) == "1"
}

func (h *Host) mayUpdate() bool { return h.Image == "" }

func (h *Host) mayTrust() bool { return h.Image != imageCLI || h.AllowTrust }

// newer says how to get a newer ribotic.
func (h *Host) newer() string {
	if h.mayUpdate() {
		return "run 'ribotic update'"
	}
	return "take a newer version of the image"
}

// text is what the user sees of an error.
func (h *Host) text(err error) string {
	if errors.Is(err, manifest.ErrNewer) {
		return err.Error() + "; " + h.newer()
	}
	return err.Error()
}
