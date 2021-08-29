// Package docker provides support for starting and stopping docker containers
// for running tests.
package docker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/pkg/errors"
	"net"
	"os/exec"
)

// Container tracks information about the docker container started for tests.
type Container struct {
	ID   string
	Host string // IP:Port
}

type ContainerDef struct {
	Image        string
	InternalPort string
	Args         []string
}

// StartContainer starts the specified container for running tests.
func StartContainer(cDef ContainerDef) (Container, error) {
	var container Container
	arg := []string{"run", "-P", "-d"}
	arg = append(arg, cDef.Args...)
	arg = append(arg, cDef.Image)

	cmd := exec.Command("docker", arg...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return container, errors.Wrap(err, "couldn't start container")
	}

	container.ID = out.String()[:12]
	cmd = exec.Command("docker", "inspect", container.ID) //nolint:gosec
	out.Reset()
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return container, errors.Wrap(err, "couldn't inspect container")
	}

	var doc []map[string]interface{}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		return container, errors.Wrap(err, "couldn't decode container info")
	}

	host, err := extractIPPort(doc, cDef.InternalPort)
	if err != nil {
		return container, errors.Wrap(err, "couldn't extract IP and Port of container")
	}
	container.Host = host

	return container, nil
}

// StopContainer stops and removes the specified container.
func StopContainer(id string) error {
	if err := exec.Command("docker", "stop", id).Run(); err != nil {
		return errors.Wrap(err, "couldn't stop container")
	}

	if err := exec.Command("docker", "rm", id, "-v").Run(); err != nil {
		return errors.Wrap(err, "couldn't remove container")
	}
	return nil
}

// DumpContainerLogs outputs logs from the running docker container.
func DumpContainerLogs(id string) error {
	out, err := exec.Command("docker", "logs", id).CombinedOutput()
	if err != nil {
		return errors.Wrap(err, "couldn't get container logs")
	}
	fmt.Printf("Logs for %s\n%s:", id, out)
	return nil
}

func extractIPPort(doc []map[string]interface{}, port string) (string, error) {
	nw, exists := doc[0]["NetworkSettings"]
	if !exists {
		return "", errors.New("could not get network settings")
	}
	ports, exists := nw.(map[string]interface{})["Ports"]
	if !exists {
		return "", errors.New("could not get network port settings")
	}
	tcp, exists := ports.(map[string]interface{})[port+"/tcp"]
	if !exists {
		return "", errors.New("could not get network port/tcp settings")
	}
	list, exists := tcp.([]interface{})
	if !exists {
		return "", errors.New("could not get network ports/tcp list settings")
	}

	var hostIP string
	var hostPort string
	for _, l := range list {
		data, exists := l.(map[string]interface{})
		if !exists {
			return "", errors.New("could not get network ports/tcp list data")
		}
		hostIP = data["HostIp"].(string)
		if hostIP != "::" {
			hostPort = data["HostPort"].(string)
		}
	}

	return net.JoinHostPort(hostIP, hostPort), nil
}
