// Package queue integra com o Amazon SQS (aws-sdk-go-v2).
//
// Endpoint customizado (ElasticMQ/LocalStack) é lido automaticamente pelo SDK
// das variáveis AWS_ENDPOINT_URL_SQS ou AWS_ENDPOINT_URL.
package queue

import (
	"context"
	"fmt"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"go.opentelemetry.io/contrib/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws"

	"donation-service/internal/outbox"
)

func NewSQSClient(ctx context.Context, region string) (*sqs.Client, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("carregar configuração AWS: %w", err)
	}
	otelaws.AppendMiddlewares(&cfg.APIOptions) // spans das chamadas ao SQS
	return sqs.NewFromConfig(cfg), nil
}

// SQSPublisher implementa outbox.Publisher com SendMessageBatch (até 10 mensagens).
type SQSPublisher struct {
	Client   *sqs.Client
	QueueURL string
}

func (p *SQSPublisher) PublishBatch(ctx context.Context, msgs []outbox.Message) (map[int64]error, error) {
	entries := make([]types.SendMessageBatchRequestEntry, 0, len(msgs))
	for _, m := range msgs {
		attrs := map[string]types.MessageAttributeValue{
			"event_type": {DataType: aws.String("String"), StringValue: aws.String(m.EventType)},
			"event_id":   {DataType: aws.String("String"), StringValue: aws.String(m.EventID)},
		}
		// traceparent/tracestate: o worker continua o trace (limite do SQS: 10 atributos)
		for k, v := range m.PublishContext {
			attrs[k] = types.MessageAttributeValue{DataType: aws.String("String"), StringValue: aws.String(v)}
		}
		entries = append(entries, types.SendMessageBatchRequestEntry{
			Id:                aws.String(strconv.FormatInt(m.ID, 10)),
			MessageBody:       aws.String(string(m.Payload)),
			MessageAttributes: attrs,
		})
	}

	out, err := p.Client.SendMessageBatch(ctx, &sqs.SendMessageBatchInput{
		QueueUrl: aws.String(p.QueueURL),
		Entries:  entries,
	})
	if err != nil {
		return nil, err
	}

	failed := make(map[int64]error, len(out.Failed))
	for _, f := range out.Failed {
		id, _ := strconv.ParseInt(aws.ToString(f.Id), 10, 64)
		failed[id] = fmt.Errorf("%s: %s", aws.ToString(f.Code), aws.ToString(f.Message))
	}
	return failed, nil
}
