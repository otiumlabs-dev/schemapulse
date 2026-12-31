package store

import (
	"context"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type DynamoStore struct {
	ddb   *dynamodb.Client
	table string
}

type accountItem struct {
	PK string `dynamodbav:"pk"`
	SK string `dynamodbav:"sk"`
	Account
}

type keyIndexItem struct {
	PK         string `dynamodbav:"pk"`
	SK         string `dynamodbav:"sk"`
	CustomerID string `dynamodbav:"customer_id"`
}

type monitorItem struct {
	PK string `dynamodbav:"pk"`
	SK string `dynamodbav:"sk"`
	Monitor
}

type runLogItem struct {
	PK  string `dynamodbav:"pk"`
	SK  string `dynamodbav:"sk"`
	TTL int64  `dynamodbav:"ttl"`
	RunLog
}

func NewDynamoStore(cfg aws.Config, table string) *DynamoStore {
	return &DynamoStore{
		ddb:   dynamodb.NewFromConfig(cfg),
		table: table,
	}
}

func (d *DynamoStore) UpsertAccount(ctx context.Context, acc Account) error {
	item, err := attributevalue.MarshalMap(accountItem{
		PK:      "CUST#" + acc.CustomerID,
		SK:      "ACCOUNT",
		Account: acc,
	})
	if err != nil {
		return err
	}
	if _, err := d.ddb.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item:      item,
	}); err != nil {
		return err
	}
	if acc.APIKeyHash != "" {
		ki, err := attributevalue.MarshalMap(keyIndexItem{
			PK:         "KEY#" + acc.APIKeyHash,
			SK:         "MAP",
			CustomerID: acc.CustomerID,
		})
		if err != nil {
			return err
		}
		_, err = d.ddb.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(d.table),
			Item:      ki,
		})
		return err
	}
	return nil
}

func (d *DynamoStore) GetAccountByKeyHash(ctx context.Context, keyHash string) (Account, error) {
	out, err := d.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "KEY#" + keyHash},
			"sk": &types.AttributeValueMemberS{Value: "MAP"},
		},
	})
	if err != nil {
		return Account{}, err
	}
	if out.Item == nil {
		return Account{}, ErrUnauthorized
	}
	var ki keyIndexItem
	if err := attributevalue.UnmarshalMap(out.Item, &ki); err != nil {
		return Account{}, err
	}
	return d.GetAccountByCustomerID(ctx, ki.CustomerID)
}

func (d *DynamoStore) GetAccountByCustomerID(ctx context.Context, customerID string) (Account, error) {
	out, err := d.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "CUST#" + customerID},
			"sk": &types.AttributeValueMemberS{Value: "ACCOUNT"},
		},
	})
	if err != nil {
		return Account{}, err
	}
	if out.Item == nil {
		return Account{}, ErrNotFound
	}
	var item accountItem
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return Account{}, err
	}
	return item.Account, nil
}

func (d *DynamoStore) UpsertMonitor(ctx context.Context, mon Monitor) error {
	item, err := attributevalue.MarshalMap(monitorItem{
		PK:      "CUST#" + mon.CustomerID,
		SK:      "MON#" + mon.ID,
		Monitor: mon,
	})
	if err != nil {
		return err
	}
	_, err = d.ddb.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item:      item,
	})
	return err
}

func (d *DynamoStore) GetMonitor(ctx context.Context, customerID, monitorID string) (Monitor, error) {
	out, err := d.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "CUST#" + customerID},
			"sk": &types.AttributeValueMemberS{Value: "MON#" + monitorID},
		},
	})
	if err != nil {
		return Monitor{}, err
	}
	if out.Item == nil {
		return Monitor{}, ErrNotFound
	}
	var mi monitorItem
	if err := attributevalue.UnmarshalMap(out.Item, &mi); err != nil {
		return Monitor{}, err
	}
	return mi.Monitor, nil
}

func (d *DynamoStore) ListMonitorsByCustomer(ctx context.Context, customerID string) ([]Monitor, error) {
	out, err := d.ddb.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		KeyConditionExpression: aws.String("pk = :pk AND begins_with(sk, :prefix)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk":     &types.AttributeValueMemberS{Value: "CUST#" + customerID},
			":prefix": &types.AttributeValueMemberS{Value: "MON#"},
		},
	})
	if err != nil {
		return nil, err
	}
	res := make([]Monitor, 0, len(out.Items))
	for _, it := range out.Items {
		var mi monitorItem
		if err := attributevalue.UnmarshalMap(it, &mi); err != nil {
			return nil, err
		}
		res = append(res, mi.Monitor)
	}
	return res, nil
}

func (d *DynamoStore) ListAllEnabledMonitors(ctx context.Context) ([]Monitor, error) {
	out, err := d.ddb.Scan(ctx, &dynamodb.ScanInput{
		TableName:        aws.String(d.table),
		FilterExpression: aws.String("begins_with(sk, :prefix) AND enabled = :enabled"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":prefix":  &types.AttributeValueMemberS{Value: "MON#"},
			":enabled": &types.AttributeValueMemberBOOL{Value: true},
		},
	})
	if err != nil {
		return nil, err
	}
	res := make([]Monitor, 0, len(out.Items))
	for _, it := range out.Items {
		var mi monitorItem
		if err := attributevalue.UnmarshalMap(it, &mi); err != nil {
			return nil, err
		}
		res = append(res, mi.Monitor)
	}
	return res, nil
}

func (d *DynamoStore) DeleteMonitor(ctx context.Context, customerID, monitorID string) error {
	_, err := d.ddb.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "CUST#" + customerID},
			"sk": &types.AttributeValueMemberS{Value: "MON#" + monitorID},
		},
		ConditionExpression: aws.String("attribute_exists(pk)"),
	})
	if err != nil {
		var ccf *types.ConditionalCheckFailedException
		if errors.As(err, &ccf) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (d *DynamoStore) AppendRunLog(ctx context.Context, entry RunLog) error {
	item, err := attributevalue.MarshalMap(runLogItem{
		PK:     "RUN#" + entry.MonitorID,
		SK:     entry.CheckedAt.UTC().Format(time.RFC3339Nano) + "#" + entry.ID,
		TTL:    entry.CheckedAt.Add(30 * 24 * time.Hour).Unix(),
		RunLog: entry,
	})
	if err != nil {
		return err
	}
	_, err = d.ddb.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item:      item,
	})
	return err
}

func (d *DynamoStore) ListRunLogs(ctx context.Context, monitorID string, limit int) ([]RunLog, error) {
	if limit <= 0 {
		limit = 30
	}
	out, err := d.ddb.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		KeyConditionExpression: aws.String("pk = :pk"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: "RUN#" + monitorID},
		},
		ScanIndexForward: aws.Bool(false),
		Limit:            aws.Int32(int32(limit)),
	})
	if err != nil {
		return nil, err
	}
	res := make([]RunLog, 0, len(out.Items))
	for _, it := range out.Items {
		var ri runLogItem
		if err := attributevalue.UnmarshalMap(it, &ri); err != nil {
			return nil, err
		}
		res = append(res, ri.RunLog)
	}
	return res, nil
}
