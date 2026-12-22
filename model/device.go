package model

import "gorm.io/gorm"

// Device represents a device.
//
// NetPort decides who opens the TCP connection. Empty: the analyzer connects to the device server
// and is recognised by NetAddress. Filled: the analyzer is the TCP server and the device server
// connects to NetAddress:NetPort.
type Device struct {
	gorm.Model
	Name          string      `json:"name" gorm:"not null"`
	DeviceModelID uint        `json:"device_model_id" gorm:"not null;index"`
	DeviceModel   DeviceModel `json:"device_model" gorm:"foreignKey:device_model_id"`
	Serial        string      `json:"serial"`
	NetAddress    string      `json:"net_address" gorm:"not null"`
	NetPort       string      `json:"net_port" gorm:"not null;default:''"`
}
