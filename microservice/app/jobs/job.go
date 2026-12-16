package jobs

import (
	"encoding/json"
	"fmt"
	"github.com/allotroper/floqex/microservice/app/jobs/add_document_index"
	"github.com/allotroper/floqex/microservice/app/jobs/create_segment_index"
	"github.com/allotroper/floqex/microservice/app/jobs/delete_dataset_index"
	"github.com/allotroper/floqex/microservice/app/jobs/delete_document_index"
	"github.com/allotroper/floqex/microservice/app/jobs/disable_segment_index"
	"github.com/allotroper/floqex/microservice/app/jobs/listen_document_indexing"
	"github.com/allotroper/floqex/microservice/app/jobs/update_segment_index"
	"github.com/allotroper/floqex/microservice/config"
	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/allotroper/floqex/microservice/library/mq"
	"log"
	"reflect"
	"strconv"
	"sync"
)

const ListenDocumentIndexingJobQueue = "indexing"

var queueIndexingMessage = make(chan []byte)

var callbackHandleChan = make(chan map[string]interface{})

type Message struct {
	Text string `json:"text"`
}

var wg sync.WaitGroup

func Handler(host string, port int, vhost string, username string, password string) {
	w := config.LoadWorker()
	maxBufferConcurrency, err := strconv.Atoi(w.MaxBufferGoroutinePoolNum)
	if err != nil {
		log.Fatalf("type of 'MAX_BUFFER_GOROUTINE_POOL_NUM' is not int")
		return
	}

	maxIndexingConcurrency, err := strconv.Atoi(w.MaxChatGoroutinePoolNum)
	if err != nil {
		log.Fatalf("type of 'MAX_CHAT_GOROUTINE_POOL_NUM' is not int")
		return
	}

	connector := mq.RabbitMQConnector{}
	go connector.ListenMessageQueue(host, port, vhost, username, password, ListenDocumentIndexingJobQueue, queueIndexingMessage)

	processQueue := func(queue chan []byte, bufferPool chan struct{}, requestPool chan struct{}) {
		defer close(bufferPool)

		for message := range queue {
			var command Command
			if err := json.Unmarshal(message, &command); err != nil {
				logger.ErrorString("Jobs", "Decode", "Invalid job envelope")
				continue
			}

			wg.Add(1)
			bufferPool <- struct{}{}

			go func() {
				defer wg.Done()
				defer func() { <-bufferPool }()
				Reflection(command.CommandName, command.Container, &requestPool)
			}()
		}
	}

	go processQueue(queueIndexingMessage, make(chan struct{}, maxBufferConcurrency), make(chan struct{}, maxIndexingConcurrency))

	wg.Wait()
}

func Reflection(method string, command string, requestPool *chan struct{}) {
	jobMap := map[string]reflect.Type{
		"ListenDocumentIndexingJob": reflect.TypeOf(&listen_document_indexing.ListenDocumentIndexingJob{}),
		"DisableSegmentIndicesJob":  reflect.TypeOf(&disable_segment_index.DisableSegmentIndicesJob{}),
		"UpdateSegmentIndicesJob":   reflect.TypeOf(&update_segment_index.UpdateSegmentIndicesJob{}),
		"DeleteDatasetIndicesJob":   reflect.TypeOf(&delete_dataset_index.DeleteDatasetIndicesJob{}),
		"CreateSegmentIndicesJob":   reflect.TypeOf(&create_segment_index.CreateSegmentIndicesJob{}),
		"AddDocumentIndicesJob":     reflect.TypeOf(&add_document_index.AddDocumentIndicesJob{}),
		"DeleteDocumentIndicesJob":  reflect.TypeOf(&delete_document_index.DeleteDocumentIndicesJob{}),
	}

	if jobType, ok := jobMap[method]; !ok {
		logger.ErrorString("Jobs", "Reflection", "Unknown job")
		return
	} else {
		job := reflect.New(jobType).Elem()
		if err := json.Unmarshal([]byte(command), job.Addr().Interface()); err != nil || job.IsNil() {
			logger.ErrorString("Jobs", "Invalid payload", method)
			return
		}

		methodValue := job.MethodByName("Handle")
		if methodValue.IsValid() {
			methodValue.Call(nil)
		} else {
			logger.ErrorString("Jobs", "Reflection", fmt.Sprintf("Handle method not found for: %s", method))
			return
		}
	}

}
