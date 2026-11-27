package daemon

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"s1panel/internal/config"
	"s1panel/internal/sensors"
)

type sensorInst struct {
	key string // type + canonical YAML: unchanged definitions survive reloads
	s   sensors.Sensor
}

func sensorKey(e config.SensorEntry) string {
	b, _ := yaml.Marshal(&e.Node)
	return e.Type + "\x00" + string(b)
}

// swapSensors diffs by instance name: unchanged ones are kept (histories survive),
// changed/removed ones are stopped, new ones created. On error nothing changes.
func (d *Daemon) swapSensors(cfg *config.Config) error {
	next := map[string]sensorInst{}
	var created []sensors.Sensor
	fail := func(err error) error {
		for _, s := range created {
			s.Stop()
		}
		return err
	}
	env := sensors.Env{
		ScriptsDir: cfg.ScriptsDir,
		Log:        d.log,
	}
	added := 0
	for i, e := range cfg.Sensors {
		key := sensorKey(e)
		node := e.Node
		s, err := sensors.New(e.Type, &node, env)
		if err != nil {
			return fail(fmt.Errorf("sensors[%d] (%s): %w", i, e.Type, err))
		}
		name := s.Name()
		if _, dup := next[name]; dup {
			s.Stop()
			return fail(fmt.Errorf("sensors[%d]: duplicate instance name %q", i, name))
		}
		if old, ok := d.sensors[name]; ok && old.key == key {
			s.Stop() // keep the old instance
			next[name] = old
			continue
		}
		created = append(created, s)
		next[name] = sensorInst{key: key, s: s}
		added++
	}
	removed := 0
	for name, old := range d.sensors {
		if n, ok := next[name]; !ok || n.s != old.s {
			old.s.Stop()
			removed++
		}
	}
	d.sensors = next
	d.log.Info("sensors", "total", len(next), "added", added, "removed", removed)
	return nil
}

func (d *Daemon) sensorMap() map[string]sensors.Sensor {
	m := make(map[string]sensors.Sensor, len(d.sensors))
	for k, v := range d.sensors {
		m[k] = v.s
	}
	return m
}
