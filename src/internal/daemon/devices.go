package daemon

import (
	"fmt"
	"path/filepath"
	"time"

	"s1panel/internal/lcd"
	"s1panel/internal/led"
)

// LCDStartDelay is the cool-down before the first LCD write (upstream 1000 ms).
const LCDStartDelay = time.Second

// openDevices never fails: a missing device is logged and the engine keeps rendering.
func (d *Daemon) openDevices() {
	c := d.cfg
	lcdPort := ""
	d.lcdPort, d.ledPath = "", ""
	if c.LCD.Enabled {
		dev, err := lcd.Find(c.LCD.Device, c.LCD.VendorID, c.LCD.ProductID)
		if err != nil {
			d.log.Error("lcd not available, rendering without it", "err", err)
		} else {
			lcdPort = dev.Port
			d.lcdPort = dev.Port
			// interface dirs are children of the device dir: .../1-8/1-8:1.1
			iface := filepath.Join(dev.Dir, fmt.Sprintf("%s:1.%d", dev.Port, c.LCD.Interface))
			u, err := lcd.OpenUSB(dev.Node(), iface, c.LCD.Interface)
			if err != nil {
				d.log.Error("lcd open failed, rendering without it", "err", err)
			} else {
				d.log.Info("lcd opened", "port", dev.Port, "node", dev.Node(), "endpoint", u.Endpoint())
				d.lcdWorker = lcd.NewWorker(u, lcd.WorkerConfig{
					StartDelay: LCDStartDelay,
					Keepalive:  c.LCD.Keepalive,
					Log:        d.log,
				})
			}
		}
	} else {
		d.log.Info("lcd disabled")
	}
	if c.LED.Enabled {
		path, _, err := led.Find(c.LED.Device, c.LED.VendorID, c.LED.ProductID, c.LED.USBPath, lcdPort)
		if err != nil {
			d.log.Error("led not available", "err", err)
		} else {
			p, err := led.Open(path)
			if err != nil {
				d.log.Error("led open failed", "err", err)
			} else {
				d.log.Info("led opened", "path", path)
				d.ledPath = path
				d.ledWorker = led.NewWorker(p, d.log)
				d.leds.setSink(d.ledWorker)
				d.leds.resend() // config values at startup, or the API override
			}
		}
	} else {
		d.log.Info("led control disabled")
	}
}

func (d *Daemon) closeDevices() {
	if d.lcdWorker != nil {
		d.lcdWorker.Close()
		d.lcdWorker = nil
	}
	if d.ledWorker != nil {
		d.leds.setSink(nil)
		d.ledWorker.Close()
		d.ledWorker = nil
	}
}
