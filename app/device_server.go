package app

import (
	"fmt"
	"net"
	"strings"

	"github.com/voidmaindev/doctra_lis_middleware/config"
	"github.com/voidmaindev/doctra_lis_middleware/driver"
	"github.com/voidmaindev/doctra_lis_middleware/log"
	"github.com/voidmaindev/doctra_lis_middleware/model"
	"github.com/voidmaindev/doctra_lis_middleware/services"
	"github.com/voidmaindev/doctra_lis_middleware/store"
	"github.com/voidmaindev/doctra_lis_middleware/tcp"
)

// DeviceServerApplication is the application for the device server.
type DeviceServerApplication struct {
	Log      *log.Logger
	Config   *config.DeviceServerSettings
	Listener net.Listener
	Store    *store.Store
	TCP      *tcp.TCP

	outbound     *outboundConnections
	stopOutbound chan struct{}
}

// SetLogger sets the logger for the device server application.
func (a *DeviceServerApplication) SetLogger(l *log.Logger) {
	a.Log = l
}

// InitApp initializes the device server application.
func (a *DeviceServerApplication) InitApp() error {
	err := a.setConfig()
	if err != nil {
		a.Log.Error("failed to set the device server config")
		return err
	}

	err = a.setListener()
	if err != nil {
		a.Log.Error("failed to set the TCP listener")
		return err
	}

	err = a.setStore()
	if err != nil {
		a.Log.Error("failed to set a store")
		return err
	}

	err = a.setTCP()
	if err != nil {
		a.Log.Error("failed to set the TCP")
		return err
	}

	return nil
}

// setConfig sets the configuration for the device server application.
func (a *DeviceServerApplication) setConfig() error {
	config, err := config.ReadDeviceServerConfig()
	if err != nil {
		a.Log.Err(err, "failed to read the device server config")
		return err
	}
	a.Config = config

	return nil
}

// setListener sets the listener for the device server application.
func (a *DeviceServerApplication) setListener() error {
	address := a.Config.Host + ":" + a.Config.Port
	listener, err := net.Listen("tcp", address)
	if err != nil {
		a.Log.Err(err, "failed to start the TCP listener")
		return err
	}

	a.Listener = listener

	return nil
}

// setStore sets the store for the device server application.
func (a *DeviceServerApplication) setStore() error {
	store, err := store.NewStore(a.Log)
	if err != nil {
		a.Log.Error("failed to create a new store")
		return err
	}

	a.Store = store

	return nil
}

// setTCP sets the TCP for the device server application.
func (a *DeviceServerApplication) setTCP() error {
	tcp := tcp.NewTCP(a.Log, a.Listener)
	a.TCP = tcp

	a.outbound = newOutboundConnections()
	a.stopOutbound = make(chan struct{})

	return nil
}

// Run runs the device server application.
func (a *DeviceServerApplication) Start() error {
	a.Log.Info("starting the device server")

	go a.TCP.AcceptConnections()
	go a.ConnectOutboundDevices()
	go a.ManageMessages()

	return nil
}

// Stop stops the device server application.
func (a *DeviceServerApplication) Stop() error {
	a.Log.Info("stopping the device server")

	close(a.stopOutbound)

	err := a.Listener.Close()
	if err != nil {
		a.Log.Err(err, "failed to stop the TCP listener")
		return err
	}

	close(a.TCP.RcvChannel)

	return nil
}

// ManageMessages manages the messages received by the device server.
func (a *DeviceServerApplication) ManageMessages() {
	for msg := range a.TCP.RcvChannel {
		go a.manageMessage(msg)
	}
}

// manageMessage manages the message received by the device server.
func (a *DeviceServerApplication) manageMessage(msg tcp.RcvData) {
	defer func() {
		msg.Wg.Done()
	}()

	conn := a.TCP.GetConn(msg.ConnString)

	if conn == nil {
		a.Log.Error("failed to get a connection by network address: " + msg.ConnString)
		return
	}

	device, err := a.Store.DeviceStore.GetByNetAddress(msg.ConnString)
	if err != nil {
		a.logReceivedMessage(msg.ConnString, msg.Data)
		a.Log.Error("failed to get a device by network address: " + msg.ConnString)
		return
	}

	err = a.processDeviceMessage(msg.Data, conn, device, a.Log, a.Store)
	if err != nil {
		a.Log.Error("failed to process the device message")
		return
	}
}

// logReceivedMessage logs a read from a device: who sent it, then the data as received.
func (a *DeviceServerApplication) logReceivedMessage(connString string, data []byte) {
	a.Log.Info("received a message from " + connString)
	a.Log.Info(string(data))
}

// newDeviceDriver reloads the device with its model and creates the driver the model names.
func (a *DeviceServerApplication) newDeviceDriver(deviceID uint, log *log.Logger, store *store.Store) (*model.Device, driver.Driver, error) {
	device, err := store.DeviceStore.GetByID(deviceID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get a device by ID: %d", deviceID)
	}

	deviceQueryService := services.NewDeviceQueryService(log, a.Config.DBSettings.QueryHost, device.Serial)

	deviceDriver, err := driver.NewDriver(device.DeviceModel.Driver, log, store, deviceQueryService)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create a driver for %s with driver name %s", device.Name, device.DeviceModel.Driver)
	}

	return device, deviceDriver, nil
}

// processDeviceMessage processes the device message.
// A read that is only keep-alive data of the device (driver.IsKeepAlive) is not logged.
func (a *DeviceServerApplication) processDeviceMessage(deviceMsg []byte, conn *tcp.ConnData, device *model.Device, log *log.Logger, store *store.Store) error {
	device, deviceDriver, err := a.newDeviceDriver(device.ID, log, store)
	if err != nil {
		a.logReceivedMessage(conn.ConnString, deviceMsg)
		log.Error(err.Error())
		return err
	}

	msg := string(deviceMsg)
	if !driver.IsKeepAlive(deviceDriver, msg) {
		a.logReceivedMessage(conn.ConnString, deviceMsg)
	}

	for k, v := range deviceDriver.DataToBeReplaced() {
		msg = strings.ReplaceAll(msg, k, v)
	}

	if deviceDriver.ReceivedSimpleACK(msg) {
		return nil
	}

	err = deviceDriver.SendSimpleACK(conn.Conn)
	if err != nil {
		log.Err(err, "failed to send an ACK message to "+device.Name)
		return err
	}

	rawDatas := driver.GetRawDatas(deviceDriver, msg, conn.PrevData)

	for _, rawData := range rawDatas {
		rd := &model.RawData{
			ConnString: conn.ConnString,
			DeviceID:   device.ID,
			Data:       []byte(rawData),
			Processed:  true,
		}

		labDatas, additionalData, err := deviceDriver.Unmarshal(rawData)
		if err != nil {
			deviceDriver.Log().Error("failed to unmarshal a raw data from " + device.Name)
			rd.Processed = false
		}

		err = deviceDriver.Store().RawDataStore.Create(rd)
		if err != nil {
			deviceDriver.Log().Error("failed to create a raw data from " + device.Name)
			return err
		}

		// TODO: Check if is query
		if labDatas == nil {
			deviceDriver.PostUnmarshalActions(conn.Conn, additionalData)
		}

		for _, labData := range labDatas {
			labData.RawDataID = rd.ID
			labData.DeviceID = device.ID

			err = deviceDriver.Store().LabDataStore.Create(labData)
			if err != nil {
				deviceDriver.Log().Error(fmt.Sprintf("failed to create a lab data from %s with barcode %s and index %d", device.Name, labData.Barcode, labData.Index))
				rd.Processed = false
				continue
			}

			if rd.Processed {
				deviceDriver.PostUnmarshalActions(conn.Conn, additionalData)
			}
		}
	}

	return nil
}
