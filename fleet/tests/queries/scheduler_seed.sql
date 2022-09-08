INSERT INTO engineers (id, name, email, password) VALUES (10001, 'Test RPC Engineer', 'rpc@test.com', crypt('test', gen_salt('bf', 8)));

INSERT INTO instances (id, aws_id, name, private_ip, state, owner) VALUES (1001, 'i-1001', 'test-instance1', '1.1.1.1', 'running', 10001);
INSERT INTO instances (id, aws_id, name, private_ip, state, owner) VALUES (1002, 'i-1002', 'test-instance2', '1.1.1.2', 'running', 10001);
INSERT INTO instances (id, aws_id, name, private_ip, state, owner) VALUES (1003, 'i-1003', 'test-instance3', '1.1.1.3', 'running', 10001);