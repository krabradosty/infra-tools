INSERT INTO engineers (id, name, email, password) VALUES (10001, 'Test RPC Engineer', 'rpc@test.com', crypt('test', gen_salt('bf', 8)));

INSERT INTO instances (id, aws_id, name, private_ip, state, owner) VALUES (1001, 'i-1001', 'test-instance1', '1.1.1.1', 'failed', 10001);
INSERT INTO instances (id, aws_id, name, private_ip, state, owner, updated) VALUES (1002, 'i-1002', 'test-instance2', '1.1.1.2', 'failed', 10001, '2022-01-01 01:01:01');
INSERT INTO instances (id, aws_id, name, private_ip, state, owner) VALUES (1003, 'i-1003', 'test-instance3', '1.1.1.3', 'terminated', 10001);
INSERT INTO instances (id, aws_id, name, private_ip, state, owner, updated) VALUES (1004, 'i-1004', 'test-instance4', '1.1.1.4', 'terminated', 10001, '2022-01-01 01:01:01');
INSERT INTO instances (id, aws_id, name, private_ip, state, owner) VALUES (1005, 'i-1005', 'test-instance5', '1.1.1.5', 'provisioned', 10001);
INSERT INTO instances (id, aws_id, name, private_ip, state, owner, updated) VALUES (1006, 'i-1006', 'test-instance6', '1.1.1.6', 'provisioned', 10001, '2022-01-01 01:01:01');